package service

import (
	"math"
	"time"

	"github.com/kosamrv-ux/vendorshield/internal/domain"
)

// BreachScoreInput holds breach events for a vendor.
type BreachScoreInput struct {
	Events []domain.BreachEvent
}

// ComputeBreachScore computes the breach sub-score (0–100).
// Higher score = greater risk.
//
// The formula accounts for:
//  1. Severity (critical, high, medium, low) — base contribution.
//  2. Recency — breaches in the last 90 days score higher than older ones.
//     Score decays exponentially with age (half-life ≈ 180 days).
//  3. Record count — large breaches (>1M records) add a volume multiplier.
//
// The final score is the sum of all per-breach contributions, capped at 100.
func ComputeBreachScore(input BreachScoreInput) float64 {
	if len(input.Events) == 0 {
		return 0.0
	}

	now := time.Now().UTC()
	total := 0.0

	for _, e := range input.Events {
		base := breachSeverityBase(e.Severity)
		recency := breachRecencyMultiplier(now, e.DisclosedAt)
		volume := breachVolumeMultiplier(e.RecordCount)

		contribution := base * recency * volume
		total += contribution
	}

	return math.Min(100.0, total)
}

// breachSeverityBase returns the base score contribution by severity.
func breachSeverityBase(sev domain.AlertSeverity) float64 {
	switch sev {
	case domain.AlertSeverityCritical:
		return 50.0
	case domain.AlertSeverityHigh:
		return 35.0
	case domain.AlertSeverityMedium:
		return 20.0
	case domain.AlertSeverityLow:
		return 10.0
	default:
		return 15.0
	}
}

// breachRecencyMultiplier returns a decay factor based on how long ago the breach occurred.
// Recent breaches score at full weight; older ones decay toward 10% weight.
// Half-life is approximately 180 days.
func breachRecencyMultiplier(now, disclosedAt time.Time) float64 {
	ageHours := now.Sub(disclosedAt).Hours()
	if ageHours < 0 {
		ageHours = 0
	}
	// Exponential decay: f(t) = 0.1 + 0.9 * e^(-t/halflife)
	halfLifeHours := 180.0 * 24.0 // 180 days
	return 0.1 + 0.9*math.Exp(-ageHours/halfLifeHours)
}

// breachVolumeMultiplier returns a multiplier based on record count.
// Small breaches (<10k records) score at baseline; large breaches score higher.
func breachVolumeMultiplier(count *int64) float64 {
	if count == nil {
		return 1.0
	}
	switch {
	case *count >= 10_000_000:
		return 2.0
	case *count >= 1_000_000:
		return 1.5
	case *count >= 100_000:
		return 1.25
	default:
		return 1.0
	}
}
