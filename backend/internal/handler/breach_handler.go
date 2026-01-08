package handler

import (
	"context"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/kosamrv-ux/vendorshield/internal/domain"
)

// BreachRepository fetches breach events from PostgreSQL.
type BreachRepository interface {
	GetBreachEvents(ctx context.Context, vendorID uuid.UUID) ([]domain.BreachEvent, error)
}

// BreachHandler exposes data breach disclosure endpoints.
type BreachHandler struct {
	repo BreachRepository
	log  *zap.Logger
}

// NewBreachHandler creates a new BreachHandler.
func NewBreachHandler(repo BreachRepository, log *zap.Logger) *BreachHandler {
	return &BreachHandler{repo: repo, log: log}
}

// BreachSummaryResponse is the API response for GET /vendors/{id}/breaches.
type BreachSummaryResponse struct {
	VendorID        string                 `json:"vendor_id"`
	TotalBreaches   int                    `json:"total_breaches"`
	TotalRecords    int64                  `json:"total_records_exposed"`
	RecentBreaches  int                    `json:"recent_breaches"` // last 365 days
	ByDataType      map[string]int         `json:"by_data_type"`
	BySeverity      map[string]int         `json:"by_severity"`
	Events          []domain.BreachEvent   `json:"events"`
}

// ListVendorBreaches handles GET /api/v1/vendors/{id}/breaches
func (h *BreachHandler) ListVendorBreaches(w http.ResponseWriter, r *http.Request) {
	vendorID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_ID", "vendor id must be a valid UUID")
		return
	}

	events, err := h.repo.GetBreachEvents(r.Context(), vendorID)
	if err != nil {
		h.log.Error("ListVendorBreaches: fetch failed",
			zap.Error(err), zap.String("vendor_id", vendorID.String()))
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "could not retrieve breach data")
		return
	}

	cutoff := time.Now().UTC().Add(-365 * 24 * time.Hour)
	var totalRecords int64
	byDataType := make(map[string]int)
	bySeverity := make(map[string]int)
	recentCount := 0

	for _, e := range events {
		if e.RecordCount != nil {
			totalRecords += *e.RecordCount
		}
		bySeverity[string(e.Severity)]++
		for _, dt := range e.DataTypes {
			byDataType[dt]++
		}
		if e.DisclosedAt.After(cutoff) {
			recentCount++
		}
	}

	writeJSON(w, http.StatusOK, BreachSummaryResponse{
		VendorID:       vendorID.String(),
		TotalBreaches:  len(events),
		TotalRecords:   totalRecords,
		RecentBreaches: recentCount,
		ByDataType:     byDataType,
		BySeverity:     bySeverity,
		Events:         events,
	})
}
