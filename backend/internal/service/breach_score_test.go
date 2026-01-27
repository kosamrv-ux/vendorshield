package service

import (
	"testing"
	"time"

	"github.com/kosamrv-ux/vendorshield/internal/domain"
)

func TestComputeBreachScore_NoEvents(t *testing.T) {
	score := ComputeBreachScore(BreachScoreInput{Events: nil})
	if score != 0.0 {
		t.Errorf("expected 0.0 for no breach events, got %f", score)
	}
}

func TestComputeBreachScore_SingleCriticalRecent(t *testing.T) {
	// A very recent critical breach should score near 50 (base) × 1.0 (recency) × 1.0 (volume)
	records := int64(1000)
	event := domain.BreachEvent{
		Severity:    domain.AlertSeverityCritical,
		DisclosedAt: time.Now().UTC().Add(-24 * time.Hour), // 1 day ago
		RecordCount: &records,
	}
	score := ComputeBreachScore(BreachScoreInput{Events: []domain.BreachEvent{event}})
	// Score should be close to 50 (with recency multiplier very close to 1.0)
	if score < 45.0 || score > 55.0 {
		t.Errorf("expected score near 50 for recent critical breach, got %f", score)
	}
}

func TestComputeBreachScore_OldBreachDecays(t *testing.T) {
	// A breach from 3 years ago should have a much lower score than a recent one
	records := int64(1000)
	recent := domain.BreachEvent{
		Severity:    domain.AlertSeverityHigh,
		DisclosedAt: time.Now().UTC().Add(-7 * 24 * time.Hour),
		RecordCount: &records,
	}
	old := domain.BreachEvent{
		Severity:    domain.AlertSeverityHigh,
		DisclosedAt: time.Now().UTC().Add(-3 * 365 * 24 * time.Hour),
		RecordCount: &records,
	}

	recentScore := ComputeBreachScore(BreachScoreInput{Events: []domain.BreachEvent{recent}})
	oldScore := ComputeBreachScore(BreachScoreInput{Events: []domain.BreachEvent{old}})

	if oldScore >= recentScore {
		t.Errorf("expected old breach (%.2f) to score lower than recent (%.2f)", oldScore, recentScore)
	}
}

func TestComputeBreachScore_LargeBreachVolumeMultiplier(t *testing.T) {
	records10M := int64(10_000_000)
	recordsSmall := int64(100)

	bigBreachEvent := domain.BreachEvent{
		Severity:    domain.AlertSeverityMedium,
		DisclosedAt: time.Now().UTC().Add(-30 * 24 * time.Hour),
		RecordCount: &records10M,
	}
	smallBreachEvent := domain.BreachEvent{
		Severity:    domain.AlertSeverityMedium,
		DisclosedAt: time.Now().UTC().Add(-30 * 24 * time.Hour),
		RecordCount: &recordsSmall,
	}

	bigScore := ComputeBreachScore(BreachScoreInput{Events: []domain.BreachEvent{bigBreachEvent}})
	smallScore := ComputeBreachScore(BreachScoreInput{Events: []domain.BreachEvent{smallBreachEvent}})

	if bigScore <= smallScore {
		t.Errorf("expected large breach (%.2f) to score higher than small (%.2f)", bigScore, smallScore)
	}
}

func TestComputeBreachScore_MultipleEventsCappedAt100(t *testing.T) {
	records := int64(10_000_000)
	events := make([]domain.BreachEvent, 10)
	for i := range events {
		events[i] = domain.BreachEvent{
			Severity:    domain.AlertSeverityCritical,
			DisclosedAt: time.Now().UTC().Add(-time.Duration(i+1) * 24 * time.Hour),
			RecordCount: &records,
		}
	}

	score := ComputeBreachScore(BreachScoreInput{Events: events})
	if score > 100.0 {
		t.Errorf("expected score capped at 100, got %f", score)
	}
}

func TestComputeBreachScore_NilRecordCount(t *testing.T) {
	// Nil record count should use volume multiplier of 1.0 (no panic)
	event := domain.BreachEvent{
		Severity:    domain.AlertSeverityLow,
		DisclosedAt: time.Now().UTC().Add(-7 * 24 * time.Hour),
		RecordCount: nil,
	}
	score := ComputeBreachScore(BreachScoreInput{Events: []domain.BreachEvent{event}})
	if score <= 0.0 {
		t.Errorf("expected positive score for low breach, got %f", score)
	}
}

func TestBreachRecencyMultiplier_VeryRecent(t *testing.T) {
	now := time.Now().UTC()
	m := breachRecencyMultiplier(now, now.Add(-1*time.Hour))
	if m < 0.99 || m > 1.0 {
		t.Errorf("expected recency multiplier near 1.0 for 1h old breach, got %f", m)
	}
}

func TestBreachRecencyMultiplier_VeryOld(t *testing.T) {
	now := time.Now().UTC()
	old := now.Add(-5 * 365 * 24 * time.Hour)
	m := breachRecencyMultiplier(now, old)
	if m < 0.1 || m > 0.15 {
		t.Errorf("expected recency multiplier near 0.1 for 5yr old breach, got %f", m)
	}
}
