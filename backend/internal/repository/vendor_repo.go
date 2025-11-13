// Package repository implements the data access layer for VendorShield.
// Each repository struct wraps a database handle and exposes methods that
// return domain types. All SQL is written explicitly — no ORM magic.
package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
	"github.com/lib/pq"

	"github.com/kosamrv-ux/vendorshield/internal/domain"
)

// ErrNotFound is returned when a queried row does not exist.
var ErrNotFound = errors.New("not found")

// ErrSlugConflict is returned when a new vendor slug is already taken.
var ErrSlugConflict = errors.New("slug already exists")

// VendorRepository handles all PostgreSQL operations for the vendors table.
type VendorRepository struct {
	db *sqlx.DB
}

// NewVendorRepository creates a new VendorRepository.
func NewVendorRepository(db *sqlx.DB) *VendorRepository {
	return &VendorRepository{db: db}
}

// List returns a paginated, filtered list of vendors.
// The filter's Page and PerPage fields are required (use DefaultVendorFilter() for defaults).
func (r *VendorRepository) List(ctx context.Context, f domain.VendorFilter) ([]domain.Vendor, int, error) {
	where, args := buildVendorWhereClause(f)
	offset := (f.Page - 1) * f.PerPage

	countQuery := fmt.Sprintf(`SELECT count(*) FROM vendors %s`, where)
	var total int
	if err := r.db.QueryRowxContext(ctx, countQuery, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("VendorRepository.List count: %w", err)
	}

	// Append pagination args
	args = append(args, f.PerPage, offset)
	limitClause := fmt.Sprintf("$%d OFFSET $%d", len(args)-1, len(args))

	query := fmt.Sprintf(`
		SELECT id, name, slug, website_url, primary_domain,
		       product_names, tier, tags, notes, is_active, created_at, updated_at
		FROM vendors
		%s
		ORDER BY name ASC
		LIMIT %s
	`, where, limitClause)

	rows, err := r.db.QueryxContext(ctx, query, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("VendorRepository.List query: %w", err)
	}
	defer rows.Close()

	vendors := make([]domain.Vendor, 0, f.PerPage)
	for rows.Next() {
		var v domain.Vendor
		if err := rows.StructScan(&v); err != nil {
			return nil, 0, fmt.Errorf("VendorRepository.List scan: %w", err)
		}
		vendors = append(vendors, v)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("VendorRepository.List rows: %w", err)
	}

	return vendors, total, nil
}

// GetByID returns the vendor with the given UUID.
// Returns ErrNotFound if no such vendor exists.
func (r *VendorRepository) GetByID(ctx context.Context, id uuid.UUID) (*domain.Vendor, error) {
	var v domain.Vendor
	err := r.db.QueryRowxContext(ctx, `
		SELECT id, name, slug, website_url, primary_domain,
		       product_names, tier, tags, notes, is_active, created_at, updated_at
		FROM vendors
		WHERE id = $1
	`, id).StructScan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("VendorRepository.GetByID: %w", err)
	}

	return &v, nil
}

// GetBySlug returns the vendor with the given URL slug.
// Returns ErrNotFound if no such vendor exists.
func (r *VendorRepository) GetBySlug(ctx context.Context, slug string) (*domain.Vendor, error) {
	var v domain.Vendor
	err := r.db.QueryRowxContext(ctx, `
		SELECT id, name, slug, website_url, primary_domain,
		       product_names, tier, tags, notes, is_active, created_at, updated_at
		FROM vendors
		WHERE slug = $1
	`, slug).StructScan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("VendorRepository.GetBySlug: %w", err)
	}

	return &v, nil
}

// Create inserts a new vendor and returns the created row with generated fields populated.
// Returns ErrSlugConflict if the slug is already taken.
func (r *VendorRepository) Create(ctx context.Context, in domain.CreateVendorInput) (*domain.Vendor, error) {
	var v domain.Vendor
	err := r.db.QueryRowxContext(ctx, `
		INSERT INTO vendors (name, slug, website_url, primary_domain, product_names, tier, tags, notes)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING id, name, slug, website_url, primary_domain,
		          product_names, tier, tags, notes, is_active, created_at, updated_at
	`,
		in.Name,
		in.Slug,
		in.WebsiteURL,
		in.PrimaryDomain,
		pq.Array(in.ProductNames),
		int(in.Tier),
		pq.Array(in.Tags),
		in.Notes,
	).StructScan(&v)
	if err != nil {
		if isUniqueViolation(err, "vendors_slug_unique") {
			return nil, ErrSlugConflict
		}

		return nil, fmt.Errorf("VendorRepository.Create: %w", err)
	}

	return &v, nil
}

// Update applies partial updates to the vendor identified by id.
// Only non-nil fields in the input are updated. Returns ErrNotFound if the vendor
// does not exist.
func (r *VendorRepository) Update(ctx context.Context, id uuid.UUID, in domain.UpdateVendorInput) (*domain.Vendor, error) {
	setClauses := make([]string, 0, 7)
	args := make([]interface{}, 0, 8)

	if in.Name != nil {
		args = append(args, *in.Name)
		setClauses = append(setClauses, fmt.Sprintf("name = $%d", len(args)))
	}
	if in.WebsiteURL != nil {
		args = append(args, *in.WebsiteURL)
		setClauses = append(setClauses, fmt.Sprintf("website_url = $%d", len(args)))
	}
	if in.PrimaryDomain != nil {
		args = append(args, *in.PrimaryDomain)
		setClauses = append(setClauses, fmt.Sprintf("primary_domain = $%d", len(args)))
	}
	if in.ProductNames != nil {
		args = append(args, pq.Array(in.ProductNames))
		setClauses = append(setClauses, fmt.Sprintf("product_names = $%d", len(args)))
	}
	if in.Tier != nil {
		args = append(args, int(*in.Tier))
		setClauses = append(setClauses, fmt.Sprintf("tier = $%d", len(args)))
	}
	if in.Tags != nil {
		args = append(args, pq.Array(in.Tags))
		setClauses = append(setClauses, fmt.Sprintf("tags = $%d", len(args)))
	}
	if in.Notes != nil {
		args = append(args, *in.Notes)
		setClauses = append(setClauses, fmt.Sprintf("notes = $%d", len(args)))
	}
	if in.IsActive != nil {
		args = append(args, *in.IsActive)
		setClauses = append(setClauses, fmt.Sprintf("is_active = $%d", len(args)))
	}

	if len(setClauses) == 0 {
		// Nothing to update; return current state
		return r.GetByID(ctx, id)
	}

	args = append(args, id)
	args = append(args, time.Now().UTC())
	setClauses = append(setClauses, fmt.Sprintf("updated_at = $%d", len(args)))

	query := fmt.Sprintf(`
		UPDATE vendors
		SET %s
		WHERE id = $%d
		RETURNING id, name, slug, website_url, primary_domain,
		          product_names, tier, tags, notes, is_active, created_at, updated_at
	`, strings.Join(setClauses, ", "), len(args)-1)

	var v domain.Vendor
	err := r.db.QueryRowxContext(ctx, query, args...).StructScan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("VendorRepository.Update: %w", err)
	}

	return &v, nil
}

// SoftDelete marks a vendor as inactive without removing its data.
func (r *VendorRepository) SoftDelete(ctx context.Context, id uuid.UUID) error {
	result, err := r.db.ExecContext(ctx, `
		UPDATE vendors SET is_active = FALSE, updated_at = now() WHERE id = $1
	`, id)
	if err != nil {
		return fmt.Errorf("VendorRepository.SoftDelete: %w", err)
	}

	n, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("VendorRepository.SoftDelete rows: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}

	return nil
}

// ListActiveDomains returns the primary_domain for all active vendors.
// Used by the DNS and SSL crawlers to determine which domains to scan.
func (r *VendorRepository) ListActiveDomains(ctx context.Context) ([]struct {
	VendorID      uuid.UUID
	PrimaryDomain string
}, error) {
	rows, err := r.db.QueryxContext(ctx, `
		SELECT id AS vendor_id, primary_domain
		FROM vendors
		WHERE is_active = TRUE
		ORDER BY tier ASC, name ASC
	`)
	if err != nil {
		return nil, fmt.Errorf("VendorRepository.ListActiveDomains: %w", err)
	}
	defer rows.Close()

	var results []struct {
		VendorID      uuid.UUID `db:"vendor_id"`
		PrimaryDomain string    `db:"primary_domain"`
	}
	for rows.Next() {
		var row struct {
			VendorID      uuid.UUID `db:"vendor_id"`
			PrimaryDomain string    `db:"primary_domain"`
		}
		if err := rows.StructScan(&row); err != nil {
			return nil, fmt.Errorf("VendorRepository.ListActiveDomains scan: %w", err)
		}
		results = append(results, row)
	}

	return results, rows.Err()
}

// buildVendorWhereClause constructs a parameterized WHERE clause from a VendorFilter.
func buildVendorWhereClause(f domain.VendorFilter) (string, []interface{}) {
	conditions := make([]string, 0, 4)
	args := make([]interface{}, 0, 4)

	if f.IsActive != nil {
		args = append(args, *f.IsActive)
		conditions = append(conditions, fmt.Sprintf("is_active = $%d", len(args)))
	}
	if f.Tier != nil {
		args = append(args, int(*f.Tier))
		conditions = append(conditions, fmt.Sprintf("tier = $%d", len(args)))
	}
	if f.Search != "" {
		args = append(args, "%"+f.Search+"%")
		conditions = append(conditions, fmt.Sprintf(
			"(name ILIKE $%d OR slug ILIKE $%d)", len(args), len(args),
		))
	}

	if len(conditions) == 0 {
		return "", args
	}

	return "WHERE " + strings.Join(conditions, " AND "), args
}

// isUniqueViolation checks whether a PostgreSQL error is a unique constraint violation
// on a specific constraint name.
func isUniqueViolation(err error, constraint string) bool {
	var pgErr *pq.Error
	if errors.As(err, &pgErr) {
		return pgErr.Code == "23505" && pgErr.Constraint == constraint
	}

	return false
}
