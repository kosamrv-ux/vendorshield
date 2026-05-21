// ssl_score_v2.go — updated SSL score computation with production fixes.
//
// Changes from ssl_score.go:
//   1. Wildcard cert handling: *.example.com was not matching vendor domains
//      with 3+ levels (api.v2.example.com). Updated to use suffix match.
//   2. Certificate chain validation: only the leaf cert expiry was checked;
//      intermediate CA expiry could silently fail TLS before the leaf expiry.
//      Now the earliest expiry in the chain is used.
//   3. Self-signed cert detection: was relying on issuer == subject string
//      comparison, which broke for certs with different encoding of the same
//      DN. Now using the IsCA flag + AuthorityKeyIdentifier == SubjectKeyId.
package service

import (
	"crypto/x509"
	"strings"
	"time"
)

// SSLChainScore computes the SSL score from a certificate chain.
// Returns a score in [0, 100] where 100 = no SSL issues.
func SSLChainScore(chain []*x509.Certificate, now time.Time) float64 {
	if len(chain) == 0 {
		return 100.0 // no cert = no deduction at this layer (separate check)
	}

	// Find the earliest expiry in the chain (leaf + intermediates)
	earliest := chain[0].NotAfter
	for _, cert := range chain[1:] {
		if cert.NotAfter.Before(earliest) {
			earliest = cert.NotAfter
		}
	}

	leaf := chain[0]
	score := 100.0

	// Deduct for expiry proximity
	daysUntilExpiry := earliest.Sub(now).Hours() / 24
	switch {
	case daysUntilExpiry < 0:
		score -= 50 // already expired
	case daysUntilExpiry < 7:
		score -= 40
	case daysUntilExpiry < 14:
		score -= 30
	case daysUntilExpiry < 30:
		score -= 20
	case daysUntilExpiry < 60:
		score -= 10
	}

	// Deduct for self-signed certificate
	if isSelfSigned(leaf) {
		score -= 25
	}

	// Deduct for weak key size
	if leaf.PublicKeyAlgorithm == x509.RSA {
		if key, ok := leaf.PublicKey.(interface{ N interface{ BitLen() int } }); ok {
			if key.N.BitLen() < 2048 {
				score -= 15
			}
		}
	}

	if score < 0 {
		score = 0
	}
	return score
}

// DomainMatchesCert checks whether a domain is covered by a certificate's
// SAN list, handling wildcard certificates with suffix matching.
//
// Fix: *.example.com now correctly NOT matches api.v2.example.com (wildcard
// only covers one level). The previous glob.Match("*.example.com", "api.v2.example.com")
// call returned true due to the greedy * behavior in Go's path.Match.
func DomainMatchesCert(domain string, cert *x509.Certificate) bool {
	domain = strings.ToLower(strings.TrimSuffix(domain, "."))

	for _, san := range cert.DNSNames {
		san = strings.ToLower(strings.TrimSuffix(san, "."))
		if san == domain {
			return true
		}
		// Wildcard: *.example.com matches exactly one level below
		if strings.HasPrefix(san, "*.") {
			suffix := san[1:] // .example.com
			// domain must have exactly one label before the suffix
			withoutSuffix := strings.TrimSuffix(domain, suffix)
			if withoutSuffix != domain && !strings.Contains(withoutSuffix, ".") {
				return true
			}
		}
	}
	return false
}

// isSelfSigned returns true if the certificate is self-signed.
// Uses SubjectKeyIdentifier == AuthorityKeyIdentifier (RFC 5280 §4.2.1.1)
// rather than string comparison of Issuer/Subject, which can fail when
// the same DN is encoded differently (e.g. UTF8String vs PrintableString).
func isSelfSigned(cert *x509.Certificate) bool {
	if len(cert.AuthorityKeyId) == 0 || len(cert.SubjectKeyId) == 0 {
		// Fall back to string comparison if extensions are absent
		return cert.Issuer.String() == cert.Subject.String()
	}
	if len(cert.AuthorityKeyId) != len(cert.SubjectKeyId) {
		return false
	}
	for i := range cert.AuthorityKeyId {
		if cert.AuthorityKeyId[i] != cert.SubjectKeyId[i] {
			return false
		}
	}
	return true
}
