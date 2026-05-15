// breach_score_fix.go — fixes for breach score computation edge cases.
// Separated from breach_score.go for reviewability.
package service

import (
	"math"
	"time"
)

// breachRecency returns a recency multiplier (0.0–1.0) for a breach event.
//
// Fix: the original implementation used a 365-day half-life, but breaches
// disclosed more than 2 years ago were still contributing ~25% of their
// original score weight. Reduced half-life to 180 days to reflect that
// very old breaches have less predictive value for current vendor risk.
//
// Old formula: multiplier = e^(-0.693 * daysAgo / 365)  [half-life 365d]
// New formula: multiplier = e^(-0.693 * daysAgo / 180)  [half-life 180d]
func breachRecency(disclosedAt time.Time) float64 {
	daysAgo := time.Since(disclosedAt).Hours() / 24
	if daysAgo < 0 {
		daysAgo = 0 // future-dated breach disclosure (data error) → full weight
	}
	halfLifeDays := 180.0
	return math.Exp(-0.693 * daysAgo / halfLifeDays)
}

// breachSeverityWeight returns the score contribution weight for a breach
// based on the number of records exposed.
//
// Fix: the previous threshold buckets had no handling for breaches with
// unknown record count (stored as -1 in the DB). These were being treated
// as 0-record breaches (lowest weight). Unknown record count should use
// a medium-high weight because undisclosed scope often indicates severity.
func breachSeverityWeight(recordsExposed int64) float64 {
	switch {
	case recordsExposed < 0: // unknown — treat as potentially large
		return 0.65
	case recordsExposed == 0:
		return 0.10
	case recordsExposed < 1_000:
		return 0.20
	case recordsExposed < 100_000:
		return 0.45
	case recordsExposed < 10_000_000:
		return 0.75
	default:
		return 1.0
	}
}

// normalizeBreachScore clamps the combined breach score to [0, 100].
// Fix: when a vendor had multiple high-severity breaches, the unnormalized
// sum could exceed 100, causing the composite score to exceed 100 and
// break the dashboard's 0–100 scale assumption.
func normalizeBreachScore(raw float64) float64 {
	return math.Min(100.0, math.Max(0.0, raw))
}
