package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/kosamrv-ux/vendorshield/internal/domain"
)

// ComparisonVendorRepo fetches vendor and score data for comparison.
type ComparisonVendorRepo interface {
	GetVendorByID(ctx context.Context, id uuid.UUID) (*domain.Vendor, error)
}

// ComparisonScoreRepo fetches scores for comparison.
type ComparisonScoreRepo interface {
	GetLatestScore(ctx context.Context, vendorID uuid.UUID) (*domain.RiskScore, error)
}

// ComparisonHandler handles vendor risk comparison.
type ComparisonHandler struct {
	vendors ComparisonVendorRepo
	scores  ComparisonScoreRepo
	log     *zap.Logger
}

// NewComparisonHandler creates a new ComparisonHandler.
func NewComparisonHandler(vendors ComparisonVendorRepo, scores ComparisonScoreRepo, log *zap.Logger) *ComparisonHandler {
	return &ComparisonHandler{vendors: vendors, scores: scores, log: log}
}

// CompareInput carries the vendor IDs to compare.
type CompareInput struct {
	VendorIDs []string `json:"vendor_ids"`
}

// VendorComparision holds a single entry in the comparison result.
type VendorComparison struct {
	Vendor    *domain.Vendor    `json:"vendor"`
	Score     *domain.RiskScore `json:"score"`
	Rank      int               `json:"rank"` // 1 = lowest risk (best), ascending
	RiskLevel string            `json:"risk_level"`
}

// CompareVendors handles POST /api/v1/vendors/compare
// Accepts up to 10 vendor IDs and returns their risk scores ranked.
func (h *ComparisonHandler) CompareVendors(w http.ResponseWriter, r *http.Request) {
	var in CompareInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", "malformed JSON body")
		return
	}

	if len(in.VendorIDs) < 2 {
		writeError(w, http.StatusUnprocessableEntity, "VALIDATION_ERROR",
			"at least 2 vendor IDs are required for comparison")
		return
	}
	if len(in.VendorIDs) > 10 {
		writeError(w, http.StatusUnprocessableEntity, "VALIDATION_ERROR",
			"comparison is limited to 10 vendors at a time")
		return
	}

	results := make([]VendorComparison, 0, len(in.VendorIDs))

	for _, idStr := range in.VendorIDs {
		id, err := uuid.Parse(idStr)
		if err != nil {
			writeError(w, http.StatusBadRequest, "INVALID_ID",
				"invalid vendor ID: "+idStr)
			return
		}

		vendor, err := h.vendors.GetVendorByID(r.Context(), id)
		if err != nil {
			h.log.Warn("CompareVendors: vendor not found", zap.String("id", idStr))
			continue
		}

		score, _ := h.scores.GetLatestScore(r.Context(), id)

		results = append(results, VendorComparison{
			Vendor: vendor,
			Score:  score,
		})
	}

	// Sort by composite score ascending (lower = safer = better rank)
	sort.Slice(results, func(i, j int) bool {
		si := scoreValue(results[i].Score)
		sj := scoreValue(results[j].Score)
		return si < sj
	})

	for i := range results {
		results[i].Rank = i + 1
		results[i].RiskLevel = riskLevelFromScore(scoreValue(results[i].Score))
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"count":   len(results),
		"vendors": results,
	})
}

func scoreValue(s *domain.RiskScore) float64 {
	if s == nil {
		return -1 // unscored vendors rank best (no data = unknown)
	}
	return s.Score
}

func riskLevelFromScore(score float64) string {
	switch {
	case score < 0:
		return "unknown"
	case score < 25:
		return "low"
	case score < 50:
		return "medium"
	case score < 75:
		return "high"
	default:
		return "critical"
	}
}
