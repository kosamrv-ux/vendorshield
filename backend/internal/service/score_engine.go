package service

import (
	"math"

	"github.com/kosamrv-ux/vendorshield/internal/domain"
)

// ScoreEngine encapsulates all scoring sub-algorithms and the composite formula.
// Extracted from ScoreService to make the scoring logic independently testable
// and to allow future changes to weights without modifying the service layer.
//
// ADR-005 documents the decision to use a weighted linear combination of
// exponential sub-scores rather than a simpler additive model.
type ScoreEngine struct {
	weights domain.ScoringWeights
}

// NewScoreEngine creates a ScoreEngine with the given weights.
func NewScoreEngine(weights domain.ScoringWeights) *ScoreEngine {
	return &ScoreEngine{weights: weights}
}

// DefaultScoreEngine returns a ScoreEngine with production-default weights.
func DefaultScoreEngine() *ScoreEngine {
	return NewScoreEngine(domain.DefaultScoringWeights())
}

// ScoreInput bundles all signal data needed to compute a composite score.
type ScoreInput struct {
	CVECounts    map[string]int
	SSLCerts     []domain.SslCert
	DNSChanges   []domain.DnsRecord
	BreachEvents []domain.BreachEvent
}

// ScoreOutput holds the results of a composite score computation.
type ScoreOutput struct {
	Composite        float64
	CVEScore         float64
	SSLScore         float64
	DNSScore         float64
	BreachScore      float64
	CriticalCVECount int
	HighCVECount     int
}

// Compute runs all sub-score algorithms and returns the composite score.
// This is the single source of truth for the scoring formula.
func (e *ScoreEngine) Compute(input ScoreInput) ScoreOutput {
	cveScore, critCount, highCount := computeCVEScoreFromCounts(input.CVECounts)
	sslScore := ComputeSSLScore(SSLScoreInput{Certs: input.SSLCerts})
	dnsScore := ComputeDNSScore(DNSScoreInput{Changes: input.DNSChanges})
	breachScore := ComputeBreachScore(BreachScoreInput{Events: input.BreachEvents})

	composite := e.weights.CVE*cveScore +
		e.weights.SSL*sslScore +
		e.weights.DNS*dnsScore +
		e.weights.Breach*breachScore

	composite = math.Min(100.0, math.Max(0.0, composite))

	return ScoreOutput{
		Composite:        composite,
		CVEScore:         cveScore,
		SSLScore:         sslScore,
		DNSScore:         dnsScore,
		BreachScore:      breachScore,
		CriticalCVECount: critCount,
		HighCVECount:     highCount,
	}
}

// computeCVEScoreFromCounts calculates the CVE sub-score from severity counts.
// Mirrors the logic in ScoreService.computeCVEScore but accepts a plain map.
func computeCVEScoreFromCounts(counts map[string]int) (score float64, critical, high int) {
	if counts == nil {
		return 0.0, 0, 0
	}

	critical = counts["CRITICAL"]
	high = counts["HIGH"]
	medium := counts["MEDIUM"]
	low := counts["LOW"]

	critScore := (1 - math.Exp(-float64(critical)/1.5)) * 100.0
	highScore := (1 - math.Exp(-float64(high)/3.0)) * 80.0
	medScore := (1 - math.Exp(-float64(medium)/5.0)) * 40.0
	lowScore := (1 - math.Exp(-float64(low)/10.0)) * 15.0

	score = math.Max(critScore, highScore*0.75) +
		medScore*0.25 +
		lowScore*0.10

	return math.Min(score, 100.0), critical, high
}

// ExplainScore returns a human-readable breakdown of how the score was computed.
// Used by the /vendors/{id}/score?explain=true endpoint.
func (e *ScoreEngine) ExplainScore(out ScoreOutput) map[string]any {
	return map[string]any{
		"composite_formula": "CVE×0.50 + SSL×0.20 + DNS×0.15 + Breach×0.15",
		"weights": map[string]float64{
			"cve":    e.weights.CVE,
			"ssl":    e.weights.SSL,
			"dns":    e.weights.DNS,
			"breach": e.weights.Breach,
		},
		"sub_scores": map[string]float64{
			"cve":    out.CVEScore,
			"ssl":    out.SSLScore,
			"dns":    out.DNSScore,
			"breach": out.BreachScore,
		},
		"weighted_contributions": map[string]float64{
			"cve":    e.weights.CVE * out.CVEScore,
			"ssl":    e.weights.SSL * out.SSLScore,
			"dns":    e.weights.DNS * out.DNSScore,
			"breach": e.weights.Breach * out.BreachScore,
		},
		"composite": out.Composite,
	}
}
