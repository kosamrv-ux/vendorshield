package service

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/kosamrv-ux/vendorshield/internal/domain"
)

// VendorRiskSummary is returned by GetVendorRiskSummary — a rich view combining
// vendor metadata, current score, and key risk indicators.
type VendorRiskSummary struct {
	Vendor       *domain.Vendor    `json:"vendor"`
	Score        *domain.RiskScore `json:"score"`
	RiskLevel    string            `json:"risk_level"`
	Trend        domain.ScoreTrend `json:"trend"`
	OpenAlerts   int               `json:"open_alerts"`
}

// AlertCountRepository provides the open alert count for a vendor.
type AlertCountRepository interface {
	CountOpenAlerts(ctx context.Context, vendorID uuid.UUID) (int, error)
}

// VendorRiskService builds combined risk summaries using ScoreEngine.
type VendorRiskService struct {
	vendors VendorRepository
	scores  ScoreRepository
	alerts  AlertCountRepository
	engine  *ScoreEngine
	log     *zap.Logger
}

// NewVendorRiskService creates a VendorRiskService.
func NewVendorRiskService(
	vendors VendorRepository,
	scores ScoreRepository,
	alerts AlertCountRepository,
	log *zap.Logger,
) *VendorRiskService {
	return &VendorRiskService{
		vendors: vendors,
		scores:  scores,
		alerts:  alerts,
		engine:  DefaultScoreEngine(),
		log:     log,
	}
}

// GetVendorRiskSummary assembles a rich risk summary for a vendor.
// Used by the vendor detail page sidebar and the comparison endpoint.
func (s *VendorRiskService) GetVendorRiskSummary(ctx context.Context, vendorID uuid.UUID) (*VendorRiskSummary, error) {
	vendor, err := s.vendors.GetVendorByID(ctx, vendorID)
	if err != nil {
		return nil, fmt.Errorf("VendorRiskService.GetVendorRiskSummary vendor: %w", err)
	}

	score, _ := s.scores.GetLatestScore(ctx, vendorID)

	var prevScore *domain.RiskScore
	if from := time.Now().UTC().Add(-24 * time.Hour); true {
		history, _ := s.scores.GetScoreHistory(ctx, vendorID, from, time.Now().UTC(), "1h")
		if len(history) > 0 {
			prevScore = &domain.RiskScore{Score: history[0].Score}
		}
	}

	trend := computeTrend(score, prevScore)
	openAlerts := 0
	if s.alerts != nil {
		openAlerts, _ = s.alerts.CountOpenAlerts(ctx, vendorID)
	}

	riskLevel := "unknown"
	if score != nil {
		riskLevel = riskLevelLabel(score.Score)
	}

	return &VendorRiskSummary{
		Vendor:     vendor,
		Score:      score,
		RiskLevel:  riskLevel,
		Trend:      trend,
		OpenAlerts: openAlerts,
	}, nil
}

// computeTrend determines whether the risk score is worsening, stable, or improving.
func computeTrend(current, previous *domain.RiskScore) domain.ScoreTrend {
	if current == nil || previous == nil {
		return domain.ScoreTrendUnknown
	}
	delta := current.Score - previous.Score
	switch {
	case delta > 5.0:
		return domain.ScoreTrendWorsening
	case delta < -5.0:
		return domain.ScoreTrendImproving
	default:
		return domain.ScoreTrendStable
	}
}

// riskLevelLabel converts a numeric score to a human-readable risk level.
func riskLevelLabel(score float64) string {
	switch {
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
