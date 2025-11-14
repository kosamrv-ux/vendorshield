package service

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"

	"github.com/kosamrv-ux/vendorshield/internal/domain"
)

// ScoreRepository is the subset of score repo methods the ScoreService requires.
type ScoreRepository interface {
	GetLatestScore(ctx context.Context, vendorID uuid.UUID) (*domain.RiskScore, error)
	GetScoreHistory(ctx context.Context, vendorID uuid.UUID, from, to time.Time, interval string) ([]domain.ScoreHistoryPoint, error)
	WriteScore(ctx context.Context, s domain.RiskScore) error
	CountCVEsBySeverity(ctx context.Context, vendorID uuid.UUID, since time.Time) (map[string]int, error)
	GetRecentCVEs(ctx context.Context, vendorID uuid.UUID, since time.Time) ([]domain.CveRecord, error)
}

// ScoreService computes and retrieves vendor risk scores.
type ScoreService struct {
	scores  ScoreRepository
	cache   *redis.Client
	weights domain.ScoringWeights
	log     *zap.Logger
}

// NewScoreService creates a new ScoreService with default scoring weights.
func NewScoreService(scores ScoreRepository, cache *redis.Client, log *zap.Logger) *ScoreService {
	return &ScoreService{
		scores:  scores,
		cache:   cache,
		weights: domain.DefaultScoringWeights(),
		log:     log,
	}
}

// GetCurrentScore returns the most recent risk score for a vendor.
// It checks the Redis cache first (5-minute TTL), then falls back to ClickHouse.
func (s *ScoreService) GetCurrentScore(ctx context.Context, vendorID uuid.UUID) (*domain.RiskScore, error) {
	cacheKey := fmt.Sprintf("vs:score:%s", vendorID.String())

	// Cache hit
	if data, err := s.cache.Get(ctx, cacheKey).Bytes(); err == nil {
		var score domain.RiskScore
		if jsonErr := json.Unmarshal(data, &score); jsonErr == nil {
			return &score, nil
		}
	}

	// Cache miss — query ClickHouse
	score, err := s.scores.GetLatestScore(ctx, vendorID)
	if err != nil {
		return nil, fmt.Errorf("ScoreService.GetCurrentScore: %w", err)
	}

	// Re-populate cache
	if data, marshalErr := json.Marshal(score); marshalErr == nil {
		if setErr := s.cache.Set(ctx, cacheKey, data, 5*time.Minute).Err(); setErr != nil {
			s.log.Warn("failed to cache score", zap.Error(setErr))
		}
	}

	return score, nil
}

// GetHistory returns score history for a vendor within the specified time window.
func (s *ScoreService) GetHistory(
	ctx context.Context,
	vendorID uuid.UUID,
	from, to time.Time,
	interval string,
) (*domain.ScoreHistory, error) {
	if from.After(to) {
		return nil, fmt.Errorf("from must be before to")
	}

	maxWindow := 365 * 24 * time.Hour
	if to.Sub(from) > maxWindow {
		return nil, fmt.Errorf("time range cannot exceed 365 days")
	}

	points, err := s.scores.GetScoreHistory(ctx, vendorID, from, to, interval)
	if err != nil {
		return nil, fmt.Errorf("ScoreService.GetHistory: %w", err)
	}

	return &domain.ScoreHistory{
		VendorID: vendorID,
		From:     from,
		To:       to,
		Interval: interval,
		Points:   points,
	}, nil
}

// ComputeAndSave recomputes a vendor's risk score from current scan data and persists it.
// This is called by the ingest handler after new scan results arrive.
// It also refreshes the Redis cache and returns the new score.
func (s *ScoreService) ComputeAndSave(ctx context.Context, vendorID uuid.UUID) (*domain.RiskScore, error) {
	// CVE sub-score: look back 90 days
	cveLookback := time.Now().UTC().Add(-90 * 24 * time.Hour)
	cveCounts, err := s.scores.CountCVEsBySeverity(ctx, vendorID, cveLookback)
	if err != nil {
		return nil, fmt.Errorf("ScoreService.ComputeAndSave CVE counts: %w", err)
	}

	cveScore, criticalCount, highCount := s.computeCVEScore(cveCounts)

	// For SSL and DNS sub-scores, we rely on the latest scan_result data.
	// In MVP, these are read from the most recent scan result in ClickHouse.
	// Full implementation reads ssl_certs and dns_records tables.
	// Here we use placeholder sub-scores for the skeleton.
	sslScore := s.computeSSLScore(ctx, vendorID)
	dnsScore := s.computeDNSScore(ctx, vendorID)

	// Breach sub-score: if a breach was disclosed in the last 365 days, add to score.
	// Full implementation queries breach_events from PostgreSQL.
	breachScore := 0.0

	// Composite score: weighted sum, clamped to [0, 100]
	composite := s.weights.CVE*cveScore +
		s.weights.SSL*sslScore +
		s.weights.DNS*dnsScore +
		s.weights.Breach*breachScore

	composite = math.Min(100.0, math.Max(0.0, composite))

	score := domain.RiskScore{
		VendorID:         vendorID,
		ComputedAt:       time.Now().UTC(),
		Score:            composite,
		CVEScore:         cveScore,
		DNSScore:         dnsScore,
		SSLScore:         sslScore,
		BreachScore:      breachScore,
		CriticalCVECount: uint16(criticalCount),
		HighCVECount:     uint16(highCount),
		ScoreVersion:     1,
	}

	if err := s.scores.WriteScore(ctx, score); err != nil {
		return nil, fmt.Errorf("ScoreService.ComputeAndSave write: %w", err)
	}

	// Refresh cache
	cacheKey := fmt.Sprintf("vs:score:%s", vendorID.String())
	if data, marshalErr := json.Marshal(&score); marshalErr == nil {
		if setErr := s.cache.Set(ctx, cacheKey, data, 5*time.Minute).Err(); setErr != nil {
			s.log.Warn("failed to refresh score cache", zap.Error(setErr),
				zap.String("vendor_id", vendorID.String()))
		}
	}

	s.log.Info("risk score computed",
		zap.String("vendor_id", vendorID.String()),
		zap.Float64("score", composite),
		zap.Int("critical_cves", criticalCount),
		zap.Int("high_cves", highCount),
	)

	return &score, nil
}

// computeCVEScore calculates the CVE sub-score (0–100) from severity counts.
// The formula is designed to be non-linear: a single CRITICAL CVE drives the score
// significantly; additional CVEs push it higher up to a cap.
func (s *ScoreService) computeCVEScore(counts map[string]int) (score float64, critical, high int) {
	critical = counts["CRITICAL"]
	high = counts["HIGH"]
	medium := counts["MEDIUM"]
	low := counts["LOW"]

	// Each severity contributes a diminishing-returns score
	// Formula: sum(weight_i × (1 - e^(-count_i/k))) × 100
	// k controls the saturation point (k=2 means 2 CVEs of that severity = ~63% saturation)
	critScore := (1 - math.Exp(-float64(critical)/1.5)) * 100.0
	highScore := (1 - math.Exp(-float64(high)/3.0)) * 80.0
	medScore := (1 - math.Exp(-float64(medium)/5.0)) * 40.0
	lowScore := (1 - math.Exp(-float64(low)/10.0)) * 15.0

	// Weight critical most heavily, then take the max contribution
	score = math.Max(critScore, highScore*0.75) +
		medScore*0.25 +
		lowScore*0.10

	return math.Min(score, 100.0), critical, high
}

// computeSSLScore returns an SSL health sub-score (0–100).
// In full implementation, this reads the latest ssl_certs for all hostnames.
func (s *ScoreService) computeSSLScore(_ context.Context, _ uuid.UUID) float64 {
	// Placeholder: return 0 (healthy) for MVP skeleton
	// Full implementation:
	// - expired certs: +100
	// - expiring < 14 days: +80
	// - expiring < 30 days: +40
	// - self-signed: +60
	// - invalid chain: +70
	// - TLSv1.0 or TLSv1.1: +50
	return 0.0
}

// computeDNSScore returns a DNS health sub-score (0–100).
func (s *ScoreService) computeDNSScore(_ context.Context, _ uuid.UUID) float64 {
	// Placeholder for MVP skeleton
	// Full implementation queries dns_records for changes in last 24h:
	// - NS change: +80
	// - MX change: +40
	// - A/AAAA change: +20
	return 0.0
}
