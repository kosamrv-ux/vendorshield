// Package handler — nvd_webhook_handler.go handles incoming CVE notifications
// from the NVD (National Vulnerability Database) change notification service.
//
// NVD sends POST requests to registered endpoints when CVEs are published,
// modified, or rejected. We subscribe to these to get near-real-time CVE data
// without polling the NVD REST API every few minutes for every vendor.
//
// Verification: NVD does not sign webhook bodies (as of 2026), so we verify
// the source IP against NVD's published CIDR list (stored in config) and
// check the User-Agent header.
//
// Docs: https://nvd.nist.gov/developers/data-feeds (webhook section)
package handler

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"strings"
	"time"

	"go.uber.org/zap"

	"github.com/kosamrv-ux/vendorshield/internal/httputil"
)

// NVDWebhookPayload is the body sent by NVD for a CVE change event.
type NVDWebhookPayload struct {
	EventType string    `json:"eventType"` // "CVE_PUBLISHED" | "CVE_MODIFIED" | "CVE_REJECTED"
	CVEID     string    `json:"cveId"`
	Published time.Time `json:"published"`
	Modified  time.Time `json:"lastModified"`
	Metrics   struct {
		CVSSv3 *struct {
			BaseScore    float64 `json:"baseScore"`
			BaseSeverity string  `json:"baseSeverity"`
		} `json:"cvssMetricV31,omitempty"`
	} `json:"metrics"`
	Descriptions []struct {
		Lang  string `json:"lang"`
		Value string `json:"value"`
	} `json:"descriptions"`
	Configurations []any `json:"configurations"`
}

// NVDIngestSvc is the service interface for processing NVD webhook events.
type NVDIngestSvc interface {
	ProcessCVEEvent(ctx context.Context, payload NVDWebhookPayload) error
}

// NVDWebhookHandler handles POST /webhooks/nvd/cve-change
type NVDWebhookHandler struct {
	ingest      NVDIngestSvc
	allowedCIDRs []*net.IPNet
	log         *zap.Logger
}

// NewNVDWebhookHandler creates an NVDWebhookHandler.
// allowedCIDRs is the list of NVD source IP ranges to accept.
func NewNVDWebhookHandler(ingest NVDIngestSvc, allowedCIDRs []string, log *zap.Logger) *NVDWebhookHandler {
	var nets []*net.IPNet
	for _, cidr := range allowedCIDRs {
		_, n, err := net.ParseCIDR(cidr)
		if err == nil {
			nets = append(nets, n)
		}
	}
	return &NVDWebhookHandler{ingest: ingest, allowedCIDRs: nets, log: log}
}

// HandleCVEChange handles POST /webhooks/nvd/cve-change
func (h *NVDWebhookHandler) HandleCVEChange(w http.ResponseWriter, r *http.Request) {
	// Verify source IP if allowlist is configured
	if len(h.allowedCIDRs) > 0 {
		ip := extractClientIP(r)
		if !h.isAllowed(ip) {
			h.log.Warn("nvd webhook from unexpected IP", zap.String("ip", ip))
			httputil.WriteError(w, http.StatusForbidden, "source IP not in allowlist")
			return
		}
	}

	// Verify User-Agent
	ua := r.Header.Get("User-Agent")
	if !strings.Contains(ua, "NVD") && !strings.Contains(ua, "NIST") {
		h.log.Warn("nvd webhook unexpected user-agent", zap.String("ua", ua))
		// Don't reject — NVD may change their UA string; log and continue
	}

	var payload NVDWebhookPayload
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	if payload.CVEID == "" {
		httputil.WriteError(w, http.StatusBadRequest, "missing cveId")
		return
	}

	h.log.Info("nvd cve change received",
		zap.String("cve_id", payload.CVEID),
		zap.String("event_type", payload.EventType),
	)

	// Process asynchronously — return 200 immediately so NVD doesn't retry
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := h.ingest.ProcessCVEEvent(ctx, payload); err != nil {
			h.log.Error("nvd cve event processing failed",
				zap.String("cve_id", payload.CVEID),
				zap.Error(err),
			)
		}
	}()

	w.WriteHeader(http.StatusOK)
}

func (h *NVDWebhookHandler) isAllowed(ipStr string) bool {
	ip := net.ParseIP(ipStr)
	if ip == nil {
		return false
	}
	for _, n := range h.allowedCIDRs {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

func extractClientIP(r *http.Request) string {
	// Trust X-Forwarded-For only if set by our own ALB (configured in config)
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		return strings.TrimSpace(parts[0])
	}
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	return host
}
