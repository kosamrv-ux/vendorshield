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

// CVERepository is the subset of score repo methods needed by CVEHandler.
type CVERepository interface {
	GetRecentCVEs(ctx context.Context, vendorID uuid.UUID, since time.Time) ([]domain.CveRecord, error)
	CountCVEsBySeverity(ctx context.Context, vendorID uuid.UUID, since time.Time) (map[string]int, error)
}

// CVEHandler exposes CVE-related endpoints.
type CVEHandler struct {
	repo CVERepository
	log  *zap.Logger
}

// NewCVEHandler creates a new CVEHandler.
func NewCVEHandler(repo CVERepository, log *zap.Logger) *CVEHandler {
	return &CVEHandler{repo: repo, log: log}
}

// CVEExposureResponse is the response payload for GET /vendors/{id}/cves.
type CVEExposureResponse struct {
	VendorID        string              `json:"vendor_id"`
	Since           time.Time           `json:"since"`
	TotalCount      int                 `json:"total_count"`
	WithExploit     int                 `json:"with_exploit"`
	WithPatch       int                 `json:"with_patch"`
	BySeverity      map[string]int      `json:"by_severity"`
	TopCVEs         []domain.CveRecord  `json:"top_cves"`
}

// ListVendorCVEs handles GET /api/v1/vendors/{id}/cves
// Accepts optional query params: days (default 90), limit (default 20).
func (h *CVEHandler) ListVendorCVEs(w http.ResponseWriter, r *http.Request) {
	vendorID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_ID", "vendor id must be a valid UUID")
		return
	}

	days := 90
	if d := r.URL.Query().Get("days"); d != "" {
		if parsed, err := strconv.Atoi(d); err == nil && parsed > 0 && parsed <= 365 {
			days = parsed
		}
	}

	limit := 20
	if l := r.URL.Query().Get("limit"); l != "" {
		if parsed, err := strconv.Atoi(l); err == nil && parsed > 0 && parsed <= 100 {
			limit = parsed
		}
	}

	since := time.Now().UTC().Add(-time.Duration(days) * 24 * time.Hour)

	cves, err := h.repo.GetRecentCVEs(r.Context(), vendorID, since)
	if err != nil {
		h.log.Error("ListVendorCVEs: fetch failed",
			zap.Error(err), zap.String("vendor_id", vendorID.String()))
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "could not retrieve CVE data")
		return
	}

	counts, err := h.repo.CountCVEsBySeverity(r.Context(), vendorID, since)
	if err != nil {
		h.log.Error("ListVendorCVEs: count failed",
			zap.Error(err), zap.String("vendor_id", vendorID.String()))
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "could not count CVEs")
		return
	}

	withExploit := 0
	withPatch := 0
	for _, c := range cves {
		if c.HasExploit {
			withExploit++
		}
		if c.PatchAvailable {
			withPatch++
		}
	}

	topCVEs := cves
	if len(topCVEs) > limit {
		topCVEs = topCVEs[:limit]
	}

	writeJSON(w, http.StatusOK, CVEExposureResponse{
		VendorID:    vendorID.String(),
		Since:       since,
		TotalCount:  len(cves),
		WithExploit: withExploit,
		WithPatch:   withPatch,
		BySeverity:  counts,
		TopCVEs:     topCVEs,
	})
}
