package domain

import (
	"time"

	"github.com/google/uuid"
)

// RiskScore is the computed composite risk score for a vendor at a point in time.
// Scores range from 0.0 (no risk) to 100.0 (maximum risk).
type RiskScore struct {
	VendorID         uuid.UUID `ch:"vendor_id"          json:"vendor_id"`
	ComputedAt       time.Time `ch:"computed_at"        json:"computed_at"`
	Score            float64   `ch:"score"              json:"score"`
	CVEScore         float64   `ch:"cve_score"          json:"cve_score"`
	DNSScore         float64   `ch:"dns_score"          json:"dns_score"`
	SSLScore         float64   `ch:"ssl_score"          json:"ssl_score"`
	BreachScore      float64   `ch:"breach_score"       json:"breach_score"`
	CriticalCVECount uint16    `ch:"critical_cve_count" json:"critical_cve_count"`
	HighCVECount     uint16    `ch:"high_cve_count"     json:"high_cve_count"`
	OpenSSLIssues    uint8     `ch:"open_ssl_issues"    json:"open_ssl_issues"`
	DNSChanges24h    uint8     `ch:"dns_changes_24h"    json:"dns_changes_24h"`
	ScoreVersion     uint8     `ch:"score_version"      json:"score_version"`
}

// ScoreHistoryPoint represents a single data point in a vendor's score history.
// Used for the trending chart in the UI.
type ScoreHistoryPoint struct {
	T           time.Time `ch:"t"           json:"t"`
	Score       float64   `ch:"score"       json:"score"`
	CVEScore    float64   `ch:"cve_score"   json:"cve_score"`
	SSLScore    float64   `ch:"ssl_score"   json:"ssl_score"`
	DNSScore    float64   `ch:"dns_score"   json:"dns_score"`
	BreachScore float64   `ch:"breach_score" json:"breach_score"`
}

// ScoreHistory is the response payload for the vendor score history endpoint.
type ScoreHistory struct {
	VendorID uuid.UUID           `json:"vendor_id"`
	From     time.Time           `json:"from"`
	To       time.Time           `json:"to"`
	Interval string              `json:"interval"`
	Points   []ScoreHistoryPoint `json:"points"`
}

// ScoringWeights defines the contribution of each signal to the composite score.
// Weights must sum to 1.0.
type ScoringWeights struct {
	CVE    float64 // typically 0.50
	SSL    float64 // typically 0.20
	DNS    float64 // typically 0.15
	Breach float64 // typically 0.15
}

// DefaultScoringWeights returns the current production scoring weights.
func DefaultScoringWeights() ScoringWeights {
	return ScoringWeights{
		CVE:    0.50,
		SSL:    0.20,
		DNS:    0.15,
		Breach: 0.15,
	}
}

// CVESeverity maps NVD CVSS severity labels to score contributions.
var CVESeverityWeights = map[string]float64{
	"CRITICAL": 100.0,
	"HIGH":     75.0,
	"MEDIUM":   40.0,
	"LOW":      15.0,
	"NONE":     0.0,
}

// ScanResult is the canonical ingest payload from any crawler.
type ScanResult struct {
	ScanID          uuid.UUID  `ch:"scan_id"           json:"scan_id"`
	VendorID        uuid.UUID  `ch:"vendor_id"         json:"vendor_id"`
	CrawlerType     string     `ch:"crawler_type"      json:"crawler_type"`
	ScannedAt       time.Time  `ch:"scanned_at"        json:"scanned_at"`
	Status          string     `ch:"status"            json:"status"`
	DataJSON        string     `ch:"data_json"         json:"data"`
	ErrorMsg        *string    `ch:"error_msg"         json:"error_msg,omitempty"`
	LambdaRequestID string     `ch:"lambda_request_id" json:"lambda_request_id"`
}

// CrawlerType constants for the crawler_type column.
const (
	CrawlerTypeCVE    = "cve"
	CrawlerTypeDNS    = "dns"
	CrawlerTypeSSL    = "ssl"
	CrawlerTypeBreach = "breach"
)

// ScanStatus constants for the status column.
const (
	ScanStatusOK      = "ok"
	ScanStatusError   = "error"
	ScanStatusChanged = "changed"
)

// CveRecord represents a single CVE finding associated with a vendor.
type CveRecord struct {
	CveID          string    `ch:"cve_id"          json:"cve_id"`
	VendorID       uuid.UUID `ch:"vendor_id"       json:"vendor_id"`
	PublishedAt    time.Time `ch:"published_at"    json:"published_at"`
	ModifiedAt     time.Time `ch:"modified_at"     json:"modified_at"`
	Severity       string    `ch:"severity"        json:"severity"`
	CVSSScore      float32   `ch:"cvss_score"      json:"cvss_score"`
	CVSSVector     string    `ch:"cvss_vector"     json:"cvss_vector"`
	Description    string    `ch:"description"     json:"description"`
	AffectedCPEs   []string  `ch:"affected_cpes"   json:"affected_cpes"`
	HasExploit     bool      `ch:"has_exploit"     json:"has_exploit"`
	PatchAvailable bool      `ch:"patch_available" json:"patch_available"`
	IngestedAt     time.Time `ch:"ingested_at"     json:"ingested_at"`
}

// DnsRecord represents a single DNS observation for a vendor domain.
type DnsRecord struct {
	VendorID      uuid.UUID `ch:"vendor_id"      json:"vendor_id"`
	Domain        string    `ch:"domain"         json:"domain"`
	RecordType    string    `ch:"record_type"    json:"record_type"`
	RecordValue   string    `ch:"record_value"   json:"record_value"`
	TTL           uint32    `ch:"ttl"            json:"ttl"`
	IsChange      bool      `ch:"is_change"      json:"is_change"`
	PreviousValue *string   `ch:"previous_value" json:"previous_value,omitempty"`
	ScannedAt     time.Time `ch:"scanned_at"     json:"scanned_at"`
}

// SslCert represents a TLS certificate observation for a vendor hostname.
type SslCert struct {
	VendorID       uuid.UUID `ch:"vendor_id"        json:"vendor_id"`
	Hostname       string    `ch:"hostname"         json:"hostname"`
	Port           uint16    `ch:"port"             json:"port"`
	SerialNumber   string    `ch:"serial_number"    json:"serial_number"`
	SubjectCN      string    `ch:"subject_cn"       json:"subject_cn"`
	IssuerOrg      string    `ch:"issuer_org"       json:"issuer_org"`
	NotBefore      time.Time `ch:"not_before"       json:"not_before"`
	NotAfter       time.Time `ch:"not_after"        json:"not_after"`
	DaysUntilExpiry int32    `ch:"days_until_expiry" json:"days_until_expiry"`
	SignatureAlg   string    `ch:"signature_alg"    json:"signature_alg"`
	IsSelfSigned   bool      `ch:"is_self_signed"   json:"is_self_signed"`
	ChainValid     bool      `ch:"chain_valid"      json:"chain_valid"`
	ChainError     *string   `ch:"chain_error"      json:"chain_error,omitempty"`
	TLSVersion     string    `ch:"tls_version"      json:"tls_version"`
	ScannedAt      time.Time `ch:"scanned_at"       json:"scanned_at"`
}
