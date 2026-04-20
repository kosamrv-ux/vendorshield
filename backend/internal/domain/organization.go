package domain

import (
	"time"

	"github.com/google/uuid"
)

// OrgPlan describes the subscription tier for an organization.
type OrgPlan string

const (
	OrgPlanStarter    OrgPlan = "starter"
	OrgPlanGrowth     OrgPlan = "growth"
	OrgPlanEnterprise OrgPlan = "enterprise"
)

// Organization is the top-level tenant entity. All resources (vendors,
// alert policies, audit logs) are scoped to an Organization.
type Organization struct {
	ID        uuid.UUID `db:"id"         json:"id"`
	Name      string    `db:"name"       json:"name"`
	Slug      string    `db:"slug"       json:"slug"`
	Plan      OrgPlan   `db:"plan"       json:"plan"`
	IsActive  bool      `db:"is_active"  json:"is_active"`
	Settings  []byte    `db:"settings"   json:"settings"`
	CreatedAt time.Time `db:"created_at" json:"created_at"`
	UpdatedAt time.Time `db:"updated_at" json:"updated_at"`
}

// OrgContext carries the resolved organization for the current request.
// It is set by the OrgScope middleware after JWT validation.
type OrgContext struct {
	OrgID uuid.UUID
	Plan  OrgPlan
}

// CreateOrgInput carries validated input for provisioning a new organization.
type CreateOrgInput struct {
	Name string  `json:"name" validate:"required,min=1,max=255"`
	Slug string  `json:"slug" validate:"required,min=1,max=100,slug"`
	Plan OrgPlan `json:"plan" validate:"oneof=starter growth enterprise"`
}
