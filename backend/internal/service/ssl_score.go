package service

import (
	"math"

	"github.com/kosamrv-ux/vendorshield/internal/domain"
)

// SSLScoreInput holds the aggregated SSL observations for a vendor.
type SSLScoreInput struct {
	Certs []domain.SslCert
}

// ComputeSSLScore computes the SSL sub-score (0–100) from certificate observations.
// Higher score = greater risk. A score of 0 means all certs are healthy.
//
// Scoring formula:
//   - Expired cert:          +100 (capped)
//   - Expiry < 14 days:      +80
//   - Expiry < 30 days:      +40
//   - Self-signed cert:      +60
//   - Invalid chain:         +70
//   - TLSv1.0/1.1:          +50
//   - Weak signature (MD5):  +50
//
// Multiple issues on the same hostname are additive, capped per-cert at 100.
// Final score = max(per-cert scores), so the worst cert drives the score.
func ComputeSSLScore(input SSLScoreInput) float64 {
	if len(input.Certs) == 0 {
		return 0.0
	}

	maxScore := 0.0

	for _, c := range input.Certs {
		certScore := 0.0

		switch {
		case c.DaysUntilExpiry <= 0:
			certScore += 100.0
		case c.DaysUntilExpiry <= 14:
			certScore += 80.0
		case c.DaysUntilExpiry <= 30:
			certScore += 40.0
		case c.DaysUntilExpiry <= 60:
			certScore += 15.0
		}

		if c.IsSelfSigned {
			certScore += 60.0
		}
		if !c.ChainValid {
			certScore += 70.0
		}
		if c.TLSVersion == "TLSv1.0" || c.TLSVersion == "TLSv1.1" {
			certScore += 50.0
		}
		if c.SignatureAlg == "md5WithRSAEncryption" || c.SignatureAlg == "sha1WithRSAEncryption" {
			certScore += 30.0
		}

		certScore = math.Min(100.0, certScore)
		if certScore > maxScore {
			maxScore = certScore
		}
	}

	return maxScore
}

// DNSScoreInput holds the recent DNS change observations for a vendor.
type DNSScoreInput struct {
	Changes []domain.DnsRecord
}

// ComputeDNSScore computes the DNS sub-score (0–100) from recent record changes.
// NS changes are highest risk (possible hijack); MX changes are medium risk.
//
// Scoring formula:
//   - NS record change:  +80 per change (capped at 100)
//   - MX record change:  +40 per change (capped at 100)
//   - A/AAAA change:     +20 per change (capped at 60)
//   - Other change:      +10 per change (capped at 30)
func ComputeDNSScore(input DNSScoreInput) float64 {
	nsScore := 0.0
	mxScore := 0.0
	aScore := 0.0
	otherScore := 0.0

	for _, c := range input.Changes {
		if !c.IsChange {
			continue
		}
		switch c.RecordType {
		case "NS":
			nsScore += 80.0
		case "MX":
			mxScore += 40.0
		case "A", "AAAA":
			aScore += 20.0
		default:
			otherScore += 10.0
		}
	}

	nsScore = math.Min(100.0, nsScore)
	mxScore = math.Min(100.0, mxScore)
	aScore = math.Min(60.0, aScore)
	otherScore = math.Min(30.0, otherScore)

	// Overall DNS score: max contribution from any single record type
	total := math.Max(nsScore, math.Max(mxScore, aScore)) + otherScore*0.1
	return math.Min(100.0, total)
}
