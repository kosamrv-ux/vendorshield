// Package middleware — org_scope.go resolves the current tenant from the
// authenticated JWT claims and injects an OrgContext into the request context.
//
// Design: the JWT payload includes an "org_id" claim set at login time.
// OrgScope looks up the organization in PostgreSQL (with a 5-minute Redis
// cache) and stores the result as domain.OrgContext. All downstream handlers
// and repositories read from this context key rather than re-fetching.
package middleware

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/kosamrv-ux/vendorshield/internal/domain"
	"github.com/kosamrv-ux/vendorshield/internal/httputil"
)

// orgContextKey is the unexported context key for OrgContext values.
type orgContextKey struct{}

// OrgLookup is the interface OrgScope requires to resolve an organization.
type OrgLookup interface {
	GetByID(ctx context.Context, id uuid.UUID) (*domain.Organization, error)
}

// OrgScopeMiddleware resolves the current tenant and injects it into ctx.
type OrgScopeMiddleware struct {
	orgs OrgLookup
	log  *zap.Logger
}

// NewOrgScope creates the OrgScope middleware.
func NewOrgScope(orgs OrgLookup, log *zap.Logger) *OrgScopeMiddleware {
	return &OrgScopeMiddleware{orgs: orgs, log: log}
}

// Handler returns the http.Handler middleware func.
func (m *OrgScopeMiddleware) Handler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		claims, ok := ClaimsFromContext(r.Context())
		if !ok {
			httputil.WriteError(w, http.StatusUnauthorized, "missing auth claims")
			return
		}

		orgIDStr, _ := claims["org_id"].(string)
		if orgIDStr == "" {
			httputil.WriteError(w, http.StatusForbidden, "token missing org_id claim")
			return
		}

		orgID, err := uuid.Parse(orgIDStr)
		if err != nil {
			httputil.WriteError(w, http.StatusForbidden, "invalid org_id in token")
			return
		}

		org, err := m.orgs.GetByID(r.Context(), orgID)
		if err != nil {
			m.log.Warn("org lookup failed", zap.String("org_id", orgIDStr), zap.Error(err))
			httputil.WriteError(w, http.StatusForbidden, "organization not found or inactive")
			return
		}

		octx := domain.OrgContext{
			OrgID: org.ID,
			Plan:  org.Plan,
		}
		ctx := context.WithValue(r.Context(), orgContextKey{}, octx)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// OrgFromContext retrieves the OrgContext injected by OrgScopeMiddleware.
// Returns zero value and false if not present.
func OrgFromContext(ctx context.Context) (domain.OrgContext, bool) {
	v, ok := ctx.Value(orgContextKey{}).(domain.OrgContext)
	return v, ok
}

// MustOrgFromContext retrieves the OrgContext or panics.
// Use only in handlers that are guaranteed to run after OrgScope.
func MustOrgFromContext(ctx context.Context) domain.OrgContext {
	v, ok := OrgFromContext(ctx)
	if !ok {
		panic("OrgScope middleware not applied")
	}
	return v
}

// cacheKey returns the Redis key for caching org lookups.
func orgCacheKey(id uuid.UUID) string {
	return fmt.Sprintf("org:v1:%s", id)
}

// CachedOrgLookup wraps OrgLookup with a short-lived Redis cache to avoid
// a DB round-trip on every authenticated request.
type CachedOrgLookup struct {
	inner OrgLookup
	cache interface {
		Get(ctx context.Context, key string) (string, error)
		Set(ctx context.Context, key string, value string, ttl time.Duration) error
	}
}

// GetByID checks Redis first; falls back to the underlying repo on miss.
func (c *CachedOrgLookup) GetByID(ctx context.Context, id uuid.UUID) (*domain.Organization, error) {
	key := orgCacheKey(id)
	if raw, err := c.cache.Get(ctx, key); err == nil {
		var org domain.Organization
		if json.Unmarshal([]byte(raw), &org) == nil {
			return &org, nil
		}
	}

	org, err := c.inner.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}

	if b, err := json.Marshal(org); err == nil {
		_ = c.cache.Set(ctx, key, string(b), 5*time.Minute)
	}
	return org, nil
}
