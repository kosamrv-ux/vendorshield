package handler

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/kosamrv-ux/vendorshield/internal/domain"
)

// DNSRepository fetches DNS records from ClickHouse.
type DNSRepository interface {
	GetDNSChanges(ctx context.Context, vendorID uuid.UUID, since time.Time) ([]domain.DnsRecord, error)
	GetLatestDNSRecords(ctx context.Context, vendorID uuid.UUID) ([]domain.DnsRecord, error)
}

// DNSHandler exposes DNS monitoring endpoints.
type DNSHandler struct {
	repo DNSRepository
	log  *zap.Logger
}

// NewDNSHandler creates a new DNSHandler.
func NewDNSHandler(repo DNSRepository, log *zap.Logger) *DNSHandler {
	return &DNSHandler{repo: repo, log: log}
}

// DNSSummary aggregates the current DNS state and recent changes for a vendor.
type DNSSummary struct {
	VendorID        string             `json:"vendor_id"`
	Since           time.Time          `json:"since"`
	CurrentRecords  []domain.DnsRecord `json:"current_records"`
	RecentChanges   []domain.DnsRecord `json:"recent_changes"`
	ChangeSummary   map[string]int     `json:"change_summary"` // record_type → change count
	HasAnomalies    bool               `json:"has_anomalies"`
	AnomalyTypes    []string           `json:"anomaly_types"`
}

// GetDNSSummary handles GET /api/v1/vendors/{id}/dns
// Optional query param: days (default 7, max 90)
func (h *DNSHandler) GetDNSSummary(w http.ResponseWriter, r *http.Request) {
	vendorID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_ID", "vendor id must be a valid UUID")
		return
	}

	days := 7
	if d := r.URL.Query().Get("days"); d != "" {
		if parsed, err := strconv.Atoi(d); err == nil && parsed > 0 && parsed <= 90 {
			days = parsed
		}
	}

	since := time.Now().UTC().Add(-time.Duration(days) * 24 * time.Hour)

	current, err := h.repo.GetLatestDNSRecords(r.Context(), vendorID)
	if err != nil {
		h.log.Error("GetDNSSummary: fetch current records failed",
			zap.Error(err), zap.String("vendor_id", vendorID.String()))
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "could not retrieve DNS data")
		return
	}

	changes, err := h.repo.GetDNSChanges(r.Context(), vendorID, since)
	if err != nil {
		h.log.Error("GetDNSSummary: fetch changes failed",
			zap.Error(err), zap.String("vendor_id", vendorID.String()))
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "could not retrieve DNS changes")
		return
	}

	changeSummary := make(map[string]int)
	for _, c := range changes {
		changeSummary[c.RecordType]++
	}

	// Detect anomalies: NS or MX changes are high-signal events
	var anomalyTypes []string
	if changeSummary["NS"] > 0 {
		anomalyTypes = append(anomalyTypes, "nameserver_change")
	}
	if changeSummary["MX"] > 0 {
		anomalyTypes = append(anomalyTypes, "mail_exchange_change")
	}
	if changeSummary["A"] > 3 {
		// More than 3 A record changes in the window is unusual
		anomalyTypes = append(anomalyTypes, "excessive_a_record_changes")
	}

	writeJSON(w, http.StatusOK, DNSSummary{
		VendorID:       vendorID.String(),
		Since:          since,
		CurrentRecords: current,
		RecentChanges:  changes,
		ChangeSummary:  changeSummary,
		HasAnomalies:   len(anomalyTypes) > 0,
		AnomalyTypes:   anomalyTypes,
	})
}
