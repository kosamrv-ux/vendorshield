package handler

import (
	"context"
	"net/http"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/kosamrv-ux/vendorshield/internal/domain"
)

// PortfolioVendorRepo fetches the vendor list for portfolio summary.
type PortfolioVendorRepo interface {
	ListVendors(ctx context.Context, filter domain.VendorFilter) ([]domain.Vendor, int, error)
}

// PortfolioScoreRepo fetches latest scores for each vendor.
type PortfolioScoreRepo interface {
	GetLatestScore(ctx context.Context, vendorID uuid.UUID) (*domain.RiskScore, error)
}

// PortfolioHandler exposes the portfolio-level risk summary.
type PortfolioHandler struct {
	vendors PortfolioVendorRepo
	scores  PortfolioScoreRepo
	log     *zap.Logger
}

// NewPortfolioHandler creates a new PortfolioHandler.
func NewPortfolioHandler(vendors PortfolioVendorRepo, scores PortfolioScoreRepo, log *zap.Logger) *PortfolioHandler {
	return &PortfolioHandler{vendors: vendors, scores: scores, log: log}
}

// RiskDistribution tallies vendors by risk level.
type RiskDistribution struct {
	Unknown  int `json:"unknown"`
	Low      int `json:"low"`
	Medium   int `json:"medium"`
	High     int `json:"high"`
	Critical int `json:"critical"`
}

// PortfolioSummary is the response payload for GET /api/v1/portfolio/summary.
type PortfolioSummary struct {
	TotalVendors       int              `json:"total_vendors"`
	ActiveVendors      int              `json:"active_vendors"`
	AverageScore       float64          `json:"average_score"`
	MaxScore           float64          `json:"max_score"`
	RiskDistribution   RiskDistribution `json:"risk_distribution"`
	ByTier             map[string]int   `json:"by_tier"`
	HighRiskVendors    int              `json:"high_risk_vendors"`   // score >= 75
	UnscoredVendors    int              `json:"unscored_vendors"`
}

// GetSummary handles GET /api/v1/portfolio/summary
func (h *PortfolioHandler) GetSummary(w http.ResponseWriter, r *http.Request) {
	filter := domain.DefaultVendorFilter()
	filter.PerPage = 1000 // fetch all active vendors

	vendors, total, err := h.vendors.ListVendors(r.Context(), filter)
	if err != nil {
		h.log.Error("PortfolioHandler.GetSummary: list vendors failed", zap.Error(err))
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "could not retrieve portfolio data")
		return
	}

	summary := PortfolioSummary{
		TotalVendors:  total,
		ActiveVendors: len(vendors),
		ByTier:        make(map[string]int),
	}

	scoreSum := 0.0
	scoredCount := 0

	for _, v := range vendors {
		// Tier distribution
		switch v.Tier {
		case domain.VendorTierCritical:
			summary.ByTier["critical"]++
		case domain.VendorTierImportant:
			summary.ByTier["important"]++
		case domain.VendorTierStandard:
			summary.ByTier["standard"]++
		}

		score, err := h.scores.GetLatestScore(r.Context(), v.ID)
		if err != nil || score == nil {
			summary.UnscoredVendors++
			summary.RiskDistribution.Unknown++
			continue
		}

		scoreSum += score.Score
		scoredCount++

		if score.Score > summary.MaxScore {
			summary.MaxScore = score.Score
		}

		if score.Score >= 75 {
			summary.HighRiskVendors++
		}

		switch {
		case score.Score < 25:
			summary.RiskDistribution.Low++
		case score.Score < 50:
			summary.RiskDistribution.Medium++
		case score.Score < 75:
			summary.RiskDistribution.High++
		default:
			summary.RiskDistribution.Critical++
		}
	}

	if scoredCount > 0 {
		summary.AverageScore = scoreSum / float64(scoredCount)
	}

	writeJSON(w, http.StatusOK, summary)
}
