// Package domain contains VendorShield's core business types.
// These structs are the canonical representation of domain entities
// throughout the service layer and are deliberately free of persistence
// or HTTP framework concerns.
package domain

import (
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"
)

// VendorTier classifies the operational criticality of a vendor.
// Tier 1 = critical suppliers; lower threshold for alerts.
// Tier 3 = standard vendors with default alert sensitivity.
type VendorTier int

const (
	VendorTierCritical  VendorTier = 1
	VendorTierImportant VendorTier = 2
	VendorTierStandard  VendorTier = 3
)

// Vendor represents a monitored third-party supplier.
type Vendor struct {
	ID            uuid.UUID      `db:"id"             json:"id"`
	Name          string         `db:"name"           json:"name"`
	Slug          string         `db:"slug"           json:"slug"`
	WebsiteURL    string         `db:"website_url"    json:"website_url"`
	PrimaryDomain string         `db:"primary_domain" json:"primary_domain"`
	ProductNames  pq.StringArray `db:"product_names"  json:"product_names"`
	Tier          VendorTier     `db:"tier"           json:"tier"`
	Tags          pq.StringArray `db:"tags"           json:"tags"`
	Notes         *string        `db:"notes"          json:"notes,omitempty"`
	IsActive      bool           `db:"is_active"      json:"is_active"`
	CreatedAt     time.Time      `db:"created_at"     json:"created_at"`
	UpdatedAt     time.Time      `db:"updated_at"     json:"updated_at"`
}

// VendorWithScore extends Vendor with a cached risk score for list views.
type VendorWithScore struct {
	Vendor
	CurrentScore *float64    `json:"current_score,omitempty"`
	ScoreTrend   ScoreTrend  `json:"score_trend"`
}

// ScoreTrend indicates the direction of a vendor's risk score over the last 24 hours.
type ScoreTrend string

const (
	ScoreTrendImproving  ScoreTrend = "improving"
	ScoreTrendStable     ScoreTrend = "stable"
	ScoreTrendWorsening  ScoreTrend = "worsening"
	ScoreTrendUnknown    ScoreTrend = "unknown"
)

// CreateVendorInput carries validated input for creating a new vendor.
type CreateVendorInput struct {
	Name          string     `json:"name"           validate:"required,min=1,max=255"`
	Slug          string     `json:"slug"           validate:"omitempty,min=1,max=100,slug"`
	WebsiteURL    string     `json:"website_url"    validate:"required,url"`
	PrimaryDomain string     `json:"primary_domain" validate:"required,hostname"`
	ProductNames  []string   `json:"product_names"  validate:"omitempty,dive,min=1,max=200"`
	Tier          VendorTier `json:"tier"           validate:"min=1,max=3"`
	Tags          []string   `json:"tags"           validate:"omitempty,dive,min=1,max=50"`
	Notes         *string    `json:"notes"          validate:"omitempty,max=5000"`
}

// UpdateVendorInput carries validated input for updating an existing vendor.
// All fields are optional (omit to leave unchanged).
type UpdateVendorInput struct {
	Name          *string     `json:"name"           validate:"omitempty,min=1,max=255"`
	WebsiteURL    *string     `json:"website_url"    validate:"omitempty,url"`
	PrimaryDomain *string     `json:"primary_domain" validate:"omitempty,hostname"`
	ProductNames  []string    `json:"product_names"  validate:"omitempty,dive,min=1,max=200"`
	Tier          *VendorTier `json:"tier"           validate:"omitempty,min=1,max=3"`
	Tags          []string    `json:"tags"           validate:"omitempty,dive,min=1,max=50"`
	Notes         *string     `json:"notes"          validate:"omitempty,max=5000"`
	IsActive      *bool       `json:"is_active"`
}

// VendorFilter carries query parameters for listing vendors.
type VendorFilter struct {
	Search   string
	Tier     *VendorTier
	IsActive *bool
	Page     int
	PerPage  int
}

// DefaultVendorFilter returns sensible defaults for vendor list queries.
func DefaultVendorFilter() VendorFilter {
	isActive := true
	return VendorFilter{
		IsActive: &isActive,
		Page:     1,
		PerPage:  25,
	}
}
