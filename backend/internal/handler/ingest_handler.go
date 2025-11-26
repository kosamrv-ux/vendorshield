package handler

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/kosamrv-ux/vendorshield/internal/domain"
	"github.com/kosamrv-ux/vendorshield/internal/repository"
)

// IngestSvc is the interface the IngestHandler requires from the service layer.
type IngestSvc interface {
	WriteScanResult(ctx context.Context, sr domain.ScanResult) error
	ComputeAndSave(ctx context.Context, vendorID uuid.UUID) (*domain.RiskScore, error)
}

// IngestPayload is the JSON body accepted by the internal ingest endpoint.
type IngestPayload struct {
	VendorID        string          `json:"vendor_id"`
	CrawlerType     string          `json:"crawler_type"`
	ScannedAt       time.Time       `json:"scanned_at"`
	Status          string          `json:"status"`
	Data            json.RawMessage `json:"data"`
	ErrorMsg        *string         `json:"error_msg,omitempty"`
	LambdaRequestID string          `json:"lambda_request_id"`
}

// IngestResponse is returned on successful ingest.
type IngestResponse struct {
	Ingested bool      `json:"ingested"`
	ScanID   uuid.UUID `json:"scan_id"`
}

// IngestHandler handles POST /api/internal/ingest.
// It validates the HMAC-SHA256 signature and routes scan results to ClickHouse.
type IngestHandler struct {
	ingestSvc     IngestSvc
	ingestSecret  string
	log           *zap.Logger
}

// NewIngestHandler creates a new IngestHandler.
func NewIngestHandler(svc IngestSvc, ingestSecret string, log *zap.Logger) *IngestHandler {
	return &IngestHandler{
		ingestSvc:    svc,
		ingestSecret: ingestSecret,
		log:          log,
	}
}

// Ingest handles POST /api/internal/ingest
func (h *IngestHandler) Ingest(w http.ResponseWriter, r *http.Request) {
	// Read body for both signature verification and payload parsing
	body, err := io.ReadAll(io.LimitReader(r.Body, 10<<20)) // 10 MB max
	if err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", "failed to read request body")
		return
	}
	defer r.Body.Close()

	// Verify HMAC-SHA256 signature
	sigHeader := r.Header.Get("X-VendorShield-Signature")
	if !h.verifySignature(body, sigHeader) {
		h.log.Warn("ingest request with invalid signature",
			zap.String("remote_addr", r.RemoteAddr),
			zap.String("sig_header", sigHeader),
		)
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "invalid request signature")
		return
	}

	var payload IngestPayload
	if err := json.Unmarshal(body, &payload); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", "malformed JSON body")
		return
	}

	// Validate vendor ID
	vendorID, err := uuid.Parse(payload.VendorID)
	if err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", "vendor_id must be a valid UUID")
		return
	}

	// Validate crawler type
	if !isValidCrawlerType(payload.CrawlerType) {
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST",
			fmt.Sprintf("invalid crawler_type %q: must be one of cve, dns, ssl, breach", payload.CrawlerType))
		return
	}

	// Validate status
	if !isValidScanStatus(payload.Status) {
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST",
			fmt.Sprintf("invalid status %q: must be one of ok, error, changed", payload.Status))
		return
	}

	scanID := uuid.New()
	dataJSON := string(payload.Data)
	if dataJSON == "" || dataJSON == "null" {
		dataJSON = "{}"
	}

	scanResult := domain.ScanResult{
		ScanID:          scanID,
		VendorID:        vendorID,
		CrawlerType:     payload.CrawlerType,
		ScannedAt:       payload.ScannedAt,
		Status:          payload.Status,
		DataJSON:        dataJSON,
		ErrorMsg:        payload.ErrorMsg,
		LambdaRequestID: payload.LambdaRequestID,
	}

	if err := h.ingestSvc.WriteScanResult(r.Context(), scanResult); err != nil {
		h.log.Error("failed to write scan result",
			zap.Error(err),
			zap.String("vendor_id", vendorID.String()),
			zap.String("crawler_type", payload.CrawlerType),
		)
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to store scan result")
		return
	}

	// Trigger async risk score recomputation for this vendor
	// Non-blocking: if it fails, the next crawl cycle will recompute
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		if _, err := h.ingestSvc.ComputeAndSave(ctx, vendorID); err != nil {
			h.log.Warn("async score recomputation failed",
				zap.Error(err),
				zap.String("vendor_id", vendorID.String()),
			)
		}
	}()

	h.log.Info("scan result ingested",
		zap.String("scan_id", scanID.String()),
		zap.String("vendor_id", vendorID.String()),
		zap.String("crawler_type", payload.CrawlerType),
		zap.String("status", payload.Status),
	)

	writeJSON(w, http.StatusAccepted, IngestResponse{
		Ingested: true,
		ScanID:   scanID,
	})
}

// verifySignature validates the HMAC-SHA256 request signature.
// Expected format: "sha256=<hex_digest>"
func (h *IngestHandler) verifySignature(body []byte, sigHeader string) bool {
	if !strings.HasPrefix(sigHeader, "sha256=") {
		return false
	}

	providedHex := strings.TrimPrefix(sigHeader, "sha256=")
	providedSig, err := hex.DecodeString(providedHex)
	if err != nil {
		return false
	}

	mac := hmac.New(sha256.New, []byte(h.ingestSecret))
	mac.Write(body)
	expectedSig := mac.Sum(nil)

	return hmac.Equal(providedSig, expectedSig)
}

func isValidCrawlerType(t string) bool {
	switch t {
	case domain.CrawlerTypeCVE, domain.CrawlerTypeDNS, domain.CrawlerTypeSSL, domain.CrawlerTypeBreach:
		return true
	}
	return false
}

func isValidScanStatus(s string) bool {
	switch s {
	case domain.ScanStatusOK, domain.ScanStatusError, domain.ScanStatusChanged:
		return true
	}
	return false
}
