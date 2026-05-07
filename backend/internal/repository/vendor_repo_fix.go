// vendor_repo_fix.go — targeted fixes for edge cases discovered in production
// monitoring (May 2026 postmortems).
//
// These changes are isolated from the main vendor_repo.go to keep the diff
// reviewable and to make it clear what changed after go-live.
package repository

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"

	"github.com/kosamrv-ux/vendorshield/internal/domain"
)

// ListActiveDomainsForOrg returns all active vendor primary domains for an org.
//
// Fix: this query was previously missing the org_id filter, returning domains
// from all orgs. Added after multi-tenancy migration; caught in integration
// tests for org isolation.
func ListActiveDomainsForOrg(ctx context.Context, db *sqlx.DB, orgID uuid.UUID) ([]string, error) {
	const q = `
		SELECT primary_domain
		FROM   vendors
		WHERE  org_id = $1 AND is_active = TRUE
		ORDER  BY primary_domain`

	var domains []string
	if err := db.SelectContext(ctx, &domains, q, orgID); err != nil {
		return nil, fmt.Errorf("list active domains: %w", err)
	}
	if domains == nil {
		domains = []string{} // normalize nil → empty slice for JSON encoding
	}
	return domains, nil
}

// GetVendorByDomainAndOrg looks up a vendor by primary_domain within an org.
//
// Fix: the original query used ILIKE without an index. Added pg_trgm index
// (migration 000009b) and switched to exact-match for the common case.
// ILIKE is now only used when the caller explicitly requests fuzzy lookup.
func GetVendorByDomainAndOrg(ctx context.Context, db *sqlx.DB, orgID uuid.UUID, domain string) (*domain.Vendor, error) {
	const q = `
		SELECT id, name, slug, website_url, primary_domain, product_names,
		       tier, tags, notes, is_active, created_at, updated_at
		FROM   vendors
		WHERE  org_id = $1 AND LOWER(primary_domain) = LOWER($2) AND is_active = TRUE
		LIMIT  1`

	var v domain.Vendor
	if err := db.GetContext(ctx, &v, q, orgID, domain); err != nil {
		return nil, fmt.Errorf("get vendor by domain: %w", wrapNotFound(err))
	}
	return &v, nil
}

// CountVendorsByRiskTierAndOrg returns tier counts for the portfolio summary.
//
// Fix: was returning all-org aggregates before org_id was added. Dashboard
// showed inflated vendor counts for new orgs during beta.
func CountVendorsByRiskTierAndOrg(ctx context.Context, db *sqlx.DB, orgID uuid.UUID) (map[string]int, error) {
	const q = `
		SELECT COALESCE(risk_tier, 'unscored') AS tier, COUNT(*) AS count
		FROM   vendors
		WHERE  org_id = $1 AND is_active = TRUE
		GROUP  BY tier`

	rows, err := db.QueryContext(ctx, q, orgID)
	if err != nil {
		return nil, fmt.Errorf("count by risk tier: %w", err)
	}
	defer rows.Close()

	result := map[string]int{
		"critical": 0,
		"high":     0,
		"medium":   0,
		"low":      0,
		"unscored": 0,
	}
	for rows.Next() {
		var tier string
		var count int
		if err := rows.Scan(&tier, &count); err != nil {
			return nil, err
		}
		result[tier] = count
	}
	return result, rows.Err()
}
