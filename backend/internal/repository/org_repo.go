package repository

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"

	"github.com/kosamrv-ux/vendorshield/internal/domain"
)

// OrgRepository handles persistence for Organization entities.
type OrgRepository struct {
	db *sqlx.DB
}

// NewOrgRepository creates an OrgRepository backed by the given DB.
func NewOrgRepository(db *sqlx.DB) *OrgRepository {
	return &OrgRepository{db: db}
}

// GetByID returns the organization with the given ID or ErrNotFound.
func (r *OrgRepository) GetByID(ctx context.Context, id uuid.UUID) (*domain.Organization, error) {
	const q = `
		SELECT id, name, slug, plan, is_active, settings, created_at, updated_at
		FROM   organizations
		WHERE  id = $1 AND is_active = TRUE`

	var org domain.Organization
	if err := r.db.GetContext(ctx, &org, q, id); err != nil {
		return nil, fmt.Errorf("org get by id: %w", wrapNotFound(err))
	}
	return &org, nil
}

// GetBySlug returns the organization with the given slug or ErrNotFound.
func (r *OrgRepository) GetBySlug(ctx context.Context, slug string) (*domain.Organization, error) {
	const q = `
		SELECT id, name, slug, plan, is_active, settings, created_at, updated_at
		FROM   organizations
		WHERE  slug = $1 AND is_active = TRUE`

	var org domain.Organization
	if err := r.db.GetContext(ctx, &org, q, slug); err != nil {
		return nil, fmt.Errorf("org get by slug: %w", wrapNotFound(err))
	}
	return &org, nil
}

// Create inserts a new organization and returns the persisted record.
func (r *OrgRepository) Create(ctx context.Context, in domain.CreateOrgInput) (*domain.Organization, error) {
	const q = `
		INSERT INTO organizations (name, slug, plan)
		VALUES ($1, $2, $3)
		RETURNING id, name, slug, plan, is_active, settings, created_at, updated_at`

	var org domain.Organization
	if err := r.db.GetContext(ctx, &org, q, in.Name, in.Slug, in.Plan); err != nil {
		return nil, fmt.Errorf("org create: %w", err)
	}
	return &org, nil
}

// List returns all active organizations (admin-only operation).
func (r *OrgRepository) List(ctx context.Context) ([]domain.Organization, error) {
	const q = `
		SELECT id, name, slug, plan, is_active, settings, created_at, updated_at
		FROM   organizations
		WHERE  is_active = TRUE
		ORDER  BY created_at DESC`

	var orgs []domain.Organization
	if err := r.db.SelectContext(ctx, &orgs, q); err != nil {
		return nil, fmt.Errorf("org list: %w", err)
	}
	return orgs, nil
}
