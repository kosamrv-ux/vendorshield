package service

import (
	"testing"
	"time"

	"github.com/kosamrv-ux/vendorshield/internal/domain"
)

func TestComputeSSLScore_NoSerts(t *testing.T) {
	score := ComputeSSLScore(SSLScoreInput{Certs: nil})
	if score != 0.0 {
		t.Errorf("expected 0.0 for empty certs, got %f", score)
	}
}

func TestComputeSSLScore_HealthyCert(t *testing.T) {
	cert := domain.SslCert{
		DaysUntilExpiry: 90,
		IsSelfSigned:    false,
		ChainValid:      true,
		TLSVersion:      "TLSv1.3",
		SignatureAlg:    "sha256WithRSAEncryption",
	}
	score := ComputeSSLScore(SSLScoreInput{Certs: []domain.SslCert{cert}})
	if score != 0.0 {
		t.Errorf("expected 0.0 for healthy cert, got %f", score)
	}
}

func TestComputeSSLScore_ExpiredCert(t *testing.T) {
	cert := domain.SslCert{
		DaysUntilExpiry: -5,
		IsSelfSigned:    false,
		ChainValid:      true,
		TLSVersion:      "TLSv1.3",
		SignatureAlg:    "sha256WithRSAEncryption",
	}
	score := ComputeSSLScore(SSLScoreInput{Certs: []domain.SslCert{cert}})
	if score != 100.0 {
		t.Errorf("expected 100.0 for expired cert, got %f", score)
	}
}

func TestComputeSSLScore_SelfSignedCert(t *testing.T) {
	cert := domain.SslCert{
		DaysUntilExpiry: 180,
		IsSelfSigned:    true,
		ChainValid:      false,
		TLSVersion:      "TLSv1.3",
	}
	score := ComputeSSLScore(SSLScoreInput{Certs: []domain.SslCert{cert}})
	// Self-signed (+60) + invalid chain (+70) = 130, capped at 100
	if score != 100.0 {
		t.Errorf("expected 100.0 for self-signed with invalid chain, got %f", score)
	}
}

func TestComputeSSLScore_WeakTLS(t *testing.T) {
	cert := domain.SslCert{
		DaysUntilExpiry: 180,
		IsSelfSigned:    false,
		ChainValid:      true,
		TLSVersion:      "TLSv1.0",
	}
	score := ComputeSSLScore(SSLScoreInput{Certs: []domain.SslCert{cert}})
	// Weak TLS = +50
	if score != 50.0 {
		t.Errorf("expected 50.0 for TLSv1.0, got %f", score)
	}
}

func TestComputeSSLScore_MultiCertMaxScore(t *testing.T) {
	certs := []domain.SslCert{
		{DaysUntilExpiry: 90, IsSelfSigned: false, ChainValid: true, TLSVersion: "TLSv1.3"},
		{DaysUntilExpiry: -1, IsSelfSigned: false, ChainValid: true, TLSVersion: "TLSv1.3"},
	}
	score := ComputeSSLScore(SSLScoreInput{Certs: certs})
	// One expired cert should drive score to 100
	if score != 100.0 {
		t.Errorf("expected 100.0 when one cert is expired, got %f", score)
	}
}

func TestComputeSSLScore_CriticalExpiry(t *testing.T) {
	cert := domain.SslCert{
		DaysUntilExpiry: 10,
		IsSelfSigned:    false,
		ChainValid:      true,
		TLSVersion:      "TLSv1.3",
	}
	score := ComputeSSLScore(SSLScoreInput{Certs: []domain.SslCert{cert}})
	// Expiring < 14 days = +80
	if score != 80.0 {
		t.Errorf("expected 80.0 for cert expiring in 10 days, got %f", score)
	}
}

// DNS score tests

func TestComputeDNSScore_NoChanges(t *testing.T) {
	score := ComputeDNSScore(DNSScoreInput{Changes: nil})
	if score != 0.0 {
		t.Errorf("expected 0.0 for no changes, got %f", score)
	}
}

func TestComputeDNSScore_NSChange(t *testing.T) {
	changes := []domain.DnsRecord{
		{RecordType: "NS", IsChange: true, ScannedAt: time.Now()},
	}
	score := ComputeDNSScore(DNSScoreInput{Changes: changes})
	if score != 80.0 {
		t.Errorf("expected 80.0 for single NS change, got %f", score)
	}
}

func TestComputeDNSScore_MXChange(t *testing.T) {
	changes := []domain.DnsRecord{
		{RecordType: "MX", IsChange: true, ScannedAt: time.Now()},
	}
	score := ComputeDNSScore(DNSScoreInput{Changes: changes})
	if score != 40.0 {
		t.Errorf("expected 40.0 for single MX change, got %f", score)
	}
}

func TestComputeDNSScore_NonChangeRecordsIgnored(t *testing.T) {
	records := []domain.DnsRecord{
		{RecordType: "A", IsChange: false, ScannedAt: time.Now()},
		{RecordType: "MX", IsChange: false, ScannedAt: time.Now()},
	}
	score := ComputeDNSScore(DNSScoreInput{Changes: records})
	if score != 0.0 {
		t.Errorf("expected 0.0 for non-change records, got %f", score)
	}
}

func TestComputeDNSScore_NSChangeCappedAt100(t *testing.T) {
	// 3 NS changes = 3×80 = 240, should be capped at 100
	changes := []domain.DnsRecord{
		{RecordType: "NS", IsChange: true, ScannedAt: time.Now()},
		{RecordType: "NS", IsChange: true, ScannedAt: time.Now()},
		{RecordType: "NS", IsChange: true, ScannedAt: time.Now()},
	}
	score := ComputeDNSScore(DNSScoreInput{Changes: changes})
	if score > 100.0 {
		t.Errorf("expected score <= 100, got %f", score)
	}
}
