package handler

import (
	"context"
	"encoding/csv"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/kosamrv-ux/vendorshield/internal/domain"
)

// ExportVendorRepo fetches vendor list for export.
type ExportVendorRepo interface {
	ListVendors(ctx context.Context, filter domain.VendorFilter) ([]domain.Vendor, int, error)
}

// ExportScoreRepo fetches scores for export.
type ExportScoreRepo interface {
	GetLatestScore(ctx context.Context, vendorID uuid.UUID) (*domain.RiskScore, error)
}

// ExportHandler handles data export endpoints.
type ExportHandler struct {
	vendors ExportVendorRepo
	scores  ExportScoreRepo
	log     *zap.Logger
}

// NewExportHandler creates a new ExportHandler.
func NewExportHandler(vendors ExportVendorRepo, scores ExportScoreRepo, log *zap.Logger) *ExportHandler {
	return &ExportHandler{vendors: vendors, scores: scores, log: log}
}

// ExportVendorRiskCSV handles GET /api/v1/export/vendors.csv
// Streams a CSV with all active vendors and their latest risk scores.
func (h *ExportHandler) ExportVendorRiskCSV(w http.ResponseWriter, r *http.Request) {
	filter := domain.DefaultVendorFilter()
	filter.PerPage = 10000

	vendors, _, err := h.vendors.ListVendors(r.Context(), filter)
	if err != nil {
		h.log.Error("ExportVendorRiskCSV: list vendors failed", zap.Error(err))
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "export failed")
		return
	}

	filename := fmt.Sprintf("vendorshield-risk-report-%s.csv", time.Now().UTC().Format("2006-01-02"))
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	w.Header().Set("Cache-Control", "no-cache")

	cw := csv.NewWriter(w)
	defer cw.Flush()

	// Header row
	if err := cw.Write([]string{
		"vendor_id", "name", "slug", "primary_domain", "tier",
		"composite_score", "cve_score", "ssl_score", "dns_score", "breach_score",
		"critical_cves", "high_cves", "risk_level", "score_computed_at",
	}); err != nil {
		h.log.Error("ExportVendorRiskCSV: write header failed", zap.Error(err))
		return
	}

	for _, v := range vendors {
		score, _ := h.scores.GetLatestScore(r.Context(), v.ID)

		row := []string{
			v.ID.String(),
			v.Name,
			v.Slug,
			v.PrimaryDomain,
			strconv.Itoa(int(v.Tier)),
		}

		if score != nil {
			row = append(row,
				fmt.Sprintf("%.2f", score.Score),
				fmt.Sprintf("%.2f", score.CVEScore),
				fmt.Sprintf("%.2f", score.SSLScore),
				fmt.Sprintf("%.2f", score.DNSScore),
				fmt.Sprintf("%.2f", score.BreachScore),
				strconv.Itoa(int(score.CriticalCVECount)),
				strconv.Itoa(int(score.HighCVECount)),
				riskLevelFromScore(score.Score),
				score.ComputedAt.Format(time.RFC3339),
			)
		} else {
			row = append(row, "", "", "", "", "", "", "", "unknown", "")
		}

		if err := cw.Write(row); err != nil {
			h.log.Warn("ExportVendorRiskCSV: write row failed", zap.Error(err), zap.String("vendor", v.ID.String()))
		}
	}
}
