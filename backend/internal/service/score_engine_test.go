package service

import (
	"math"
	"testing"
	"time"

	"github.com/kosamrv-ux/vendorshield/internal/domain"
)

func TestScoreEngine_ZeroInput(t *testing.T) {
	engine := DefaultScoreEngine()
	out := engine.Compute(ScoreInput{})

	if out.Composite != 0.0 {
		t.Errorf("expected 0 composite for zero input, got %f", out.Composite)
	}
	if out.CVEScore != 0.0 || out.SSLScore != 0.0 || out.DNSScore != 0.0 || out.BreachScore != 0.0 {
		t.Errorf("expected all sub-scores to be 0 for zero input: %+v", out)
	}
}

func TestScoreEngine_CompositeIsClamped(t *testing.T) {
	engine := DefaultScoreEngine()

	// Input that would produce sub-scores well above 100 each
	counts := map[string]int{
		"CRITICAL": 100,
		"HIGH":     100,
		"MEDIUM":   100,
		"LOW":      100,
	}
	criticalCert := domain.SslCert{DaysUntilExpiry: -1}
	nsChange := domain.DnsRecord{RecordType: "NS", IsChange: true, ScannedAt: time.Now()}
	records := int64(100_000_000)
	breach := domain.BreachEvent{
		Severity:    domain.AlertSeverityCritical,
		DisclosedAt: time.Now(),
		RecordCount: &records,
	}

	out := engine.Compute(ScoreInput{
		CVECounts:    counts,
		SSLCerts:     []domain.SslCert{criticalCert},
		DNSChanges:   []domain.DnsRecord{nsChange},
		BreachEvents: []domain.BreachEvent{breach},
	})

	if out.Composite > 100.0 {
		t.Errorf("composite score must be <= 100, got %f", out.Composite)
	}
	if out.Composite < 0.0 {
		t.Errorf("composite score must be >= 0, got %f", out.Composite)
	}
}

func TestScoreEngine_CVEWeightDominates(t *testing.T) {
	// With default weights (CVE=0.50), a high CVE score should dominate
	engine := DefaultScoreEngine()

	counts := map[string]int{"CRITICAL": 5}
	out := engine.Compute(ScoreInput{CVECounts: counts})

	// CVE sub-score for 5 CRITICAL CVEs: (1 - e^(-5/1.5)) * 100 ≈ 96.4
	// Weighted: 96.4 * 0.50 ≈ 48.2
	if out.Composite < 40.0 {
		t.Errorf("expected composite >= 40 with 5 critical CVEs, got %f", out.Composite)
	}
	if out.CVEScore < out.SSLScore && out.CVEScore < out.DNSScore {
		t.Errorf("CVE should drive the score higher than empty SSL/DNS signals")
	}
}

func TestScoreEngine_CustomWeights(t *testing.T) {
	// With all weight on breach (1.0) and no other signals
	weights := domain.ScoringWeights{CVE: 0, SSL: 0, DNS: 0, Breach: 1.0}
	engine := NewScoreEngine(weights)

	records := int64(1_000_000)
	breach := domain.BreachEvent{
		Severity:    domain.AlertSeverityHigh,
		DisclosedAt: time.Now().UTC().Add(-24 * time.Hour),
		RecordCount: &records,
	}

	out := engine.Compute(ScoreInput{BreachEvents: []domain.BreachEvent{breach}})

	// With weight=1.0, composite should equal breach sub-score
	if math.Abs(out.Composite-out.BreachScore) > 0.001 {
		t.Errorf("with breach weight=1.0, composite (%.4f) should equal breach score (%.4f)",
			out.Composite, out.BreachScore)
	}
}

func TestComputeCVEScoreFromCounts_SingleCritical(t *testing.T) {
	score, crit, high := computeCVEScoreFromCounts(map[string]int{"CRITICAL": 1})

	// 1 CRITICAL: (1 - e^(-1/1.5)) * 100 ≈ 48.66
	if score < 45.0 || score > 55.0 {
		t.Errorf("expected single CRITICAL CVE score near 48-50, got %f", score)
	}
	if crit != 1 {
		t.Errorf("expected critical count 1, got %d", crit)
	}
	if high != 0 {
		t.Errorf("expected high count 0, got %d", high)
	}
}

func TestComputeCVEScoreFromCounts_NilMap(t *testing.T) {
	score, crit, high := computeCVEScoreFromCounts(nil)
	if score != 0 || crit != 0 || high != 0 {
		t.Errorf("expected all zeros for nil map, got score=%f crit=%d high=%d", score, crit, high)
	}
}

func TestScoreEngine_ExplainScore(t *testing.T) {
	engine := DefaultScoreEngine()
	out := ScoreOutput{
		Composite:   45.0,
		CVEScore:    80.0,
		SSLScore:    20.0,
		DNSScore:    10.0,
		BreachScore: 5.0,
	}

	explanation := engine.ExplainScore(out)

	if _, ok := explanation["composite_formula"]; !ok {
		t.Error("explanation should include 'composite_formula'")
	}
	if _, ok := explanation["sub_scores"]; !ok {
		t.Error("explanation should include 'sub_scores'")
	}
	if _, ok := explanation["weighted_contributions"]; !ok {
		t.Error("explanation should include 'weighted_contributions'")
	}
}
