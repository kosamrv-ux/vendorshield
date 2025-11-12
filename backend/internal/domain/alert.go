package domain

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// PolicyType determines how alert conditions are evaluated.
type PolicyType string

const (
	PolicyTypeThreshold      PolicyType = "threshold"       // Score >= threshold
	PolicyTypeDelta          PolicyType = "delta"           // Score increased by >= delta within window
	PolicyTypeFirstOccurrence PolicyType = "first_occurrence" // First time a CVE/breach is detected
)

// AlertMetric is the signal that a policy evaluates.
type AlertMetric string

const (
	AlertMetricRiskScore     AlertMetric = "risk_score"
	AlertMetricCVECritical   AlertMetric = "cve_critical"
	AlertMetricCVEHigh       AlertMetric = "cve_high"
	AlertMetricSSLExpiryDays AlertMetric = "ssl_expiry_days"
	AlertMetricBreach        AlertMetric = "breach"
)

// AlertChannel defines a single delivery target for alert notifications.
type AlertChannel struct {
	Type       string `json:"type"`        // "slack" | "pagerduty" | "email"
	WebhookURL string `json:"webhook_url,omitempty"`
	Email      string `json:"email,omitempty"`
	RoutingKey string `json:"routing_key,omitempty"` // PagerDuty
}

// AlertPolicy defines when and how to send alerts for a vendor (or globally).
type AlertPolicy struct {
	ID             uuid.UUID      `db:"id"              json:"id"`
	VendorID       *uuid.UUID     `db:"vendor_id"       json:"vendor_id,omitempty"`
	Name           string         `db:"name"            json:"name"`
	PolicyType     PolicyType     `db:"policy_type"     json:"policy_type"`
	Metric         AlertMetric    `db:"metric"          json:"metric"`
	ThresholdValue *float64       `db:"threshold_value" json:"threshold_value,omitempty"`
	DeltaWindow    *time.Duration `db:"delta_window"    json:"delta_window_seconds,omitempty"`
	ChannelsJSON   string         `db:"channels"        json:"-"`
	Channels       []AlertChannel `db:"-"               json:"channels"`
	IsEnabled      bool           `db:"is_enabled"      json:"is_enabled"`
	CreatedAt      time.Time      `db:"created_at"      json:"created_at"`
	UpdatedAt      time.Time      `db:"updated_at"      json:"updated_at"`
}

// ParseChannels deserializes the JSONB channels column.
func (p *AlertPolicy) ParseChannels() error {
	if p.ChannelsJSON == "" || p.ChannelsJSON == "null" {
		p.Channels = []AlertChannel{}
		return nil
	}

	return json.Unmarshal([]byte(p.ChannelsJSON), &p.Channels)
}

// AlertSeverity classifies the urgency of an alert event.
type AlertSeverity string

const (
	AlertSeverityCritical AlertSeverity = "critical"
	AlertSeverityHigh     AlertSeverity = "high"
	AlertSeverityMedium   AlertSeverity = "medium"
	AlertSeverityLow      AlertSeverity = "low"
)

// AlertStatus represents the lifecycle state of an alert event.
type AlertStatus string

const (
	AlertStatusOpen         AlertStatus = "open"
	AlertStatusAcknowledged AlertStatus = "acknowledged"
	AlertStatusResolved     AlertStatus = "resolved"
)

// Alert represents a triggered alert event for a vendor.
type Alert struct {
	ID               uuid.UUID     `db:"id"                json:"id"`
	VendorID         uuid.UUID     `db:"vendor_id"         json:"vendor_id"`
	PolicyID         uuid.UUID     `db:"policy_id"         json:"policy_id"`
	Severity         AlertSeverity `db:"severity"          json:"severity"`
	Status           AlertStatus   `db:"status"            json:"status"`
	Title            string        `db:"title"             json:"title"`
	Message          string        `db:"message"           json:"message"`
	TriggerValue     *float64      `db:"trigger_value"     json:"trigger_value,omitempty"`
	AcknowledgedAt   *time.Time    `db:"acknowledged_at"   json:"acknowledged_at,omitempty"`
	AcknowledgedByID *uuid.UUID    `db:"acknowledged_by"   json:"acknowledged_by,omitempty"`
	AckNote          *string       `db:"ack_note"          json:"ack_note,omitempty"`
	ResolvedAt       *time.Time    `db:"resolved_at"       json:"resolved_at,omitempty"`
	CreatedAt        time.Time     `db:"created_at"        json:"created_at"`
}

// BreachEvent represents a known data breach associated with a vendor.
type BreachEvent struct {
	ID          uuid.UUID      `db:"id"           json:"id"`
	VendorID    uuid.UUID      `db:"vendor_id"    json:"vendor_id"`
	SourceURL   string         `db:"source_url"   json:"source_url"`
	BreachDate  *time.Time     `db:"breach_date"  json:"breach_date,omitempty"`
	DisclosedAt time.Time      `db:"disclosed_at" json:"disclosed_at"`
	RecordCount *int64         `db:"record_count" json:"record_count,omitempty"`
	DataTypes   []string       `db:"data_types"   json:"data_types"`
	Severity    AlertSeverity  `db:"severity"     json:"severity"`
	RawSummary  *string        `db:"raw_summary"  json:"raw_summary,omitempty"`
	CreatedAt   time.Time      `db:"created_at"   json:"created_at"`
}

// User represents an authenticated system user.
type User struct {
	ID           uuid.UUID  `db:"id"            json:"id"`
	Email        string     `db:"email"         json:"email"`
	PasswordHash string     `db:"password_hash" json:"-"`
	Role         string     `db:"role"          json:"role"`
	IsActive     bool       `db:"is_active"     json:"is_active"`
	LastLoginAt  *time.Time `db:"last_login_at" json:"last_login_at,omitempty"`
	CreatedAt    time.Time  `db:"created_at"    json:"created_at"`
}

// LoginInput carries credentials for authentication.
type LoginInput struct {
	Email    string `json:"email"    validate:"required,email"`
	Password string `json:"password" validate:"required,min=8"`
}

// LoginResponse is the successful authentication response.
type LoginResponse struct {
	AccessToken string `json:"access_token"`
	ExpiresIn   int64  `json:"expires_in"`
	TokenType   string `json:"token_type"`
	User        User   `json:"user"`
}
