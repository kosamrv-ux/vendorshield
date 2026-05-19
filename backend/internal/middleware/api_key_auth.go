// Package middleware — api_key_auth.go adds API key authentication as an
// alternative to JWT Bearer tokens. Used by machine-to-machine integrations.
//
// Auth flow:
//   Authorization: Bearer vs_<key>
//   → Detected by vs_ prefix → route to API key auth
//   → APIKeyService.Authenticate → org + scopes injected into context
//   → Standard OrgScope middleware picks up the org from context
package middleware

import (
	"context"
	"net/http"
	"strings"

	"go.uber.org/zap"

	"github.com/kosamrv-ux/vendorshield/internal/httputil"
	"github.com/kosamrv-ux/vendorshield/internal/service"
)

// APIKeyAuthenticator validates VendorShield API keys (vs_ prefix).
type APIKeyAuthenticator interface {
	Authenticate(ctx context.Context, plaintext string) (*service.APIKey, error)
}

// APIKeyAuth middleware intercepts requests with vs_-prefixed Bearer tokens
// and validates them against the api_keys table.
type APIKeyAuth struct {
	keys APIKeyAuthenticator
	log  *zap.Logger
}

// NewAPIKeyAuth creates the APIKeyAuth middleware.
func NewAPIKeyAuth(keys APIKeyAuthenticator, log *zap.Logger) *APIKeyAuth {
	return &APIKeyAuth{keys: keys, log: log}
}

// Handler returns the middleware func. It only activates for vs_-prefixed tokens;
// other Bearer tokens fall through to the JWT auth middleware.
func (m *APIKeyAuth) Handler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := extractBearerToken(r)
		if !strings.HasPrefix(token, "vs_") {
			// Not an API key — pass through to JWT auth
			next.ServeHTTP(w, r)
			return
		}

		key, err := m.keys.Authenticate(r.Context(), token)
		if err != nil {
			m.log.Warn("api key auth failed", zap.Error(err))
			httputil.WriteError(w, http.StatusUnauthorized, "invalid or expired API key")
			return
		}

		// Inject synthetic JWT-like claims so downstream middleware (OrgScope,
		// RBAC) work without knowing whether auth was via JWT or API key.
		claims := map[string]any{
			"sub":    key.ID.String(),
			"org_id": key.OrgID.String(),
			"scopes": key.Scopes,
			"auth":   "api_key",
		}
		ctx := contextWithClaims(r.Context(), claims)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// extractBearerToken parses the Authorization header.
func extractBearerToken(r *http.Request) string {
	auth := r.Header.Get("Authorization")
	if strings.HasPrefix(auth, "Bearer ") {
		return strings.TrimPrefix(auth, "Bearer ")
	}
	return ""
}

// claimsContextKey is the context key for JWT/API-key claims.
// Defined here (not in auth.go) to avoid import cycles; auth.go will
// be refactored to import this key in a follow-up.
type claimsContextKey struct{}

// contextWithClaims stores JWT-like claims in the request context.
// Uses the same key as the JWT middleware so downstream handlers are agnostic.
func contextWithClaims(ctx context.Context, claims map[string]any) context.Context {
	return context.WithValue(ctx, claimsContextKey{}, claims)
}

// ClaimsFromContext retrieves the claims map from context.
// Returns nil, false if not present.
func ClaimsFromContext(ctx context.Context) (map[string]any, bool) {
	v, ok := ctx.Value(claimsContextKey{}).(map[string]any)
	return v, ok
}
