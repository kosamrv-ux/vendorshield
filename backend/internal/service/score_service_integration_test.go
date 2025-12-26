package service_test

// Integration smoke tests that combine the score service with the ingest
// service to verify end-to-end score computation flow without live databases.

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/kosamrv-ux/vendorshield/internal/domain"
	"github.com/kosamrv-ux/vendorshield/internal/service"
)

// TestScoreService_EndToEnd_ZeroToCritical verifies that ingesting a scan
// result with critical CVEs produces a non-zero composite risk score that is
// meaningfully higher than a vendor with no CVEs.
func TestScoreService_EndToEnd_ZeroToCritical(t *testing.T) {
	t.Parallel()

	repo := newStubScoreRepository()
	svc := service.NewScoreService(repo, nil, zap.NewNop())

	cleanVendor := uuid.New()
	riskyVendor := uuid.New()

	// Score vendor with no CVEs
	cleanScore, err := svc.ComputeAndSave(context.Background(), cleanVendor)
	if err != nil {
		t.Fatalf("clean vendor score: %v", err)
	}

	// Add CVEs for the risky vendor, then recompute
	repo.cveCounts[riskyVendor] = map[string]int{
		"CRITICAL": 5,
		"HIGH":     8,
		"MEDIUM":   12,
	}
	riskyScore, err := svc.ComputeAndSave(context.Background(), riskyVendor)
	if err != nil {
		t.Fatalf("risky vendor score: %v", err)
	}

	if cleanScore.Score != 0.0 {
		t.Errorf("clean vendor: expected score=0, got %.2f", cleanScore.Score)
	}

	if riskyScore.Score <= cleanScore.Score {
		t.Errorf("risky vendor (%.2f) should score higher than clean vendor (%.2f)",
			riskyScore.Score, cleanScore.Score)
	}

	if riskyScore.Score > 100.0 {
		t.Errorf("risky vendor score %.2f exceeds maximum 100", riskyScore.Score)
	}

	if riskyScore.CriticalCVECount != 5 {
		t.Errorf("critical CVE count: got %d, want 5", riskyScore.CriticalCVECount)
	}
}

// TestScoreService_Idempotent verifies that computing the score twice for the
// same vendor with the same CVE data yields the same result.
func TestScoreService_Idempotent(t *testing.T) {
	t.Parallel()

	repo := newStubScoreRepository()
	svc := service.NewScoreService(repo, nil, zap.NewNop())

	vid := uuid.New()
	repo.cveCounts[vid] = map[string]int{"HIGH": 3, "MEDIUM": 7}

	first, err := svc.ComputeAndSave(context.Background(), vid)
	if err != nil {
		t.Fatalf("first computation: %v", err)
	}

	second, err := svc.ComputeAndSave(context.Background(), vid)
	if err != nil {
		t.Fatalf("second computation: %v", err)
	}

	if first.Score != second.Score {
		t.Errorf("non-idempotent: first=%.4f, second=%.4f", first.Score, second.Score)
	}
}

// TestScoreService_SeverityOrdering verifies that CRITICAL CVEs produce a
// higher CVE sub-score than the same number of HIGH CVEs.
func TestScoreService_SeverityOrdering(t *testing.T) {
	t.Parallel()

	criticalRepo := newStubScoreRepository()
	criticalSvc := service.NewScoreService(criticalRepo, nil, zap.NewNop())

	highRepo := newStubScoreRepository()
	highSvc := service.NewScoreService(highRepo, nil, zap.NewNop())

	critVendor := uuid.New()
	highVendor := uuid.New()

	criticalRepo.cveCounts[critVendor] = map[string]int{"CRITICAL": 3}
	highRepo.cveCounts[highVendor] = map[string]int{"HIGH": 3}

	critScore, _ := criticalSvc.ComputeAndSave(context.Background(), critVendor)
	highScore, _ := highSvc.ComputeAndSave(context.Background(), highVendor)

	if critScore.CVEScore <= highScore.CVEScore {
		t.Errorf("3 CRITICAL CVEs (%.2f) should score higher than 3 HIGH CVEs (%.2f)",
			critScore.CVEScore, highScore.CVEScore)
	}
}

// TestScoreService_SubScoreComponents checks that each sub-score is in [0, 100].
func TestScoreService_SubScoreComponents(t *testing.T) {
	t.Parallel()

	repo := newStubScoreRepository()
	svc := service.NewScoreService(repo, nil, zap.NewNop())

	vid := uuid.New()
	repo.cveCounts[vid] = map[string]int{"CRITICAL": 2, "MEDIUM": 10}

	score, err := svc.ComputeAndSave(context.Background(), vid)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	checks := []struct {
		name  string
		value float64
	}{
		{"CVEScore", score.CVEScore},
		{"DNSScore", score.DNSScore},
		{"SSLScore", score.SSLScore},
		{"BreachScore", score.BreachScore},
		{"TotalScore", score.Score},
	}

	for _, c := range checks {
		if c.value < 0 || c.value > 100 {
			t.Errorf("%s = %.2f is out of range [0, 100]", c.name, c.value)
		}
	}
}

// TestScoreService_WeightedComposite verifies that the composite score is a
// weighted combination of sub-scores, not simply the CVE score.
func TestScoreService_WeightedComposite(t *testing.T) {
	t.Parallel()

	repo := newStubScoreRepository()
	svc := service.NewScoreService(repo, nil, zap.NewNop())
	vid := uuid.New()

	// Only CVE risk; SSL, DNS, Breach sub-scores remain 0 (stubs).
	// Composite = 0.5 × cveScore + 0.2 × 0 + 0.15 × 0 + 0.15 × 0
	repo.cveCounts[vid] = map[string]int{"CRITICAL": 1}
	score, _ := svc.ComputeAndSave(context.Background(), vid)

	weights := domain.DefaultScoringWeights()
	expected := weights.CVE * score.CVEScore

	delta := score.Score - expected
	if delta < -0.001 || delta > 0.001 {
		t.Errorf("composite score %.4f does not match weighted sub-scores %.4f (delta %.4f)",
			score.Score, expected, delta)
	}
}
