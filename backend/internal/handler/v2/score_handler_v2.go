// Package v2 — score_handler_v2.go provides the v2 score endpoint with
// improved response structure including sub-score breakdown inline.
package v2

import (
	"context"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/kosamrv-ux/vendorshield/internal/domain"
	"github.com/kosamrv-ux/vendorshield/internal/httputil"
)

// ScoreSvcV2 provides the score data for v2 endpoints.
type ScoreSvcV2 interface {
	GetCurrentScore(ctx context.Context, vendorID uuid.UUID) (*domain.RiskScore, error)
	GetHistory(ctx context.Context, vendorID uuid.UUID, from, to time.Time, interval string) (*domain.ScoreHistory, error)
}

// ScoreHandlerV2 handles /api/v2/vendors/{id}/score endpoints.
type ScoreHandlerV2 struct {
	scores ScoreSvcV2
	log    *zap.Logger
}

// NewScoreHandlerV2 creates a ScoreHandlerV2.
func NewScoreHandlerV2(scores ScoreSvcV2, log *zap.Logger) *ScoreHandlerV2 {
	return &ScoreHandlerV2{scores: scores, log: log}
}

// v2ScoreResponse is the improved v2 score response structure.
// v1 required a separate /explain call; v2 includes sub-scores inline.
type v2ScoreResponse struct {
	VendorID    uuid.UUID        `json:"vendor_id"`
	Score       float64          `json:"score"`
	RiskTier    string           `json:"risk_tier"`
	SubScores   v2SubScores      `json:"sub_scores"`
	ComputedAt  time.Time        `json:"computed_at"`
	DataSources []string         `json:"data_sources"`
}

type v2SubScores struct {
	CVE    *float64 `json:"cve"`
	SSL    *float64 `json:"ssl"`
	DNS    *float64 `json:"dns"`
	Breach *float64 `json:"breach"`
}

// GetCurrentScore handles GET /api/v2/vendors/{id}/score
func (h *ScoreHandlerV2) GetCurrentScore(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	vendorID, err := uuid.Parse(idStr)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid-id", "Vendor ID must be a valid UUID")
		return
	}

	score, err := h.scores.GetCurrentScore(r.Context(), vendorID)
	if err != nil {
		writeProblem(w, http.StatusNotFound, "not-found", "Score not found for vendor")
		return
	}

	resp := v2ScoreResponse{
		VendorID:   vendorID,
		Score:      score.Composite,
		RiskTier:   riskTierLabel(&score.Composite),
		ComputedAt: score.ComputedAt,
		DataSources: []string{"nvd_cve", "ssl_monitor", "dns_monitor", "breach_feed"},
		SubScores: v2SubScores{
			CVE:    score.CVEScore,
			SSL:    score.SSLScore,
			DNS:    score.DNSScore,
			Breach: score.BreachScore,
		},
	}

	httputil.WriteJSON(w, http.StatusOK, map[string]any{"data": resp})
}
