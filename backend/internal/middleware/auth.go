// Package middleware provides HTTP middleware for the VendorShield API.
package middleware

import (
	"context"
	"net/http"
	"strings"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

// contextKey is an unexported type to avoid collisions in context values.
type contextKey string

const (
	ctxKeyUserID    contextKey = "user_id"
	ctxKeyUserRole  contextKey = "user_role"
	ctxKeyUserEmail contextKey = "user_email"
)

// VendorShieldClaims extends jwt.RegisteredClaims with application-specific fields.
type VendorShieldClaims struct {
	jwt.RegisteredClaims
	Email string `json:"email"`
	Role  string `json:"role"`
}

// Auth returns a middleware that validates JWT Bearer tokens.
// On success, user identity is stored in the request context.
// On failure, a 401 response is returned immediately.
func Auth(secret string, log *zap.Logger) func(next http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			tokenStr := extractBearerToken(r)
			if tokenStr == "" {
				writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "missing or malformed Authorization header")
				return
			}

			claims := &VendorShieldClaims{}
			token, err := jwt.ParseWithClaims(tokenStr, claims, func(t *jwt.Token) (interface{}, error) {
				if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
					return nil, jwt.ErrSignatureInvalid
				}
				return []byte(secret), nil
			})
			if err != nil || !token.Valid {
				log.Debug("jwt validation failed", zap.Error(err))
				writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "invalid or expired token")
				return
			}

			userID, err := uuid.Parse(claims.Subject)
			if err != nil {
				writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "invalid token subject")
				return
			}

			ctx := context.WithValue(r.Context(), ctxKeyUserID, userID)
			ctx = context.WithValue(ctx, ctxKeyUserRole, claims.Role)
			ctx = context.WithValue(ctx, ctxKeyUserEmail, claims.Email)

			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// RequireRole returns a middleware that enforces a minimum role.
// Role hierarchy: viewer < analyst < admin.
// Must be chained after Auth.
func RequireRole(minRole string) func(next http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			role, ok := r.Context().Value(ctxKeyUserRole).(string)
			if !ok {
				writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
				return
			}

			if !hasRequiredRole(role, minRole) {
				writeError(w, http.StatusForbidden, "FORBIDDEN",
					"your role does not permit this action")
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

// UserIDFromContext retrieves the authenticated user's UUID from the request context.
func UserIDFromContext(ctx context.Context) (uuid.UUID, bool) {
	id, ok := ctx.Value(ctxKeyUserID).(uuid.UUID)
	return id, ok
}

// UserRoleFromContext retrieves the authenticated user's role from the request context.
func UserRoleFromContext(ctx context.Context) (string, bool) {
	role, ok := ctx.Value(ctxKeyUserRole).(string)
	return role, ok
}

// roleRank maps role names to numeric ranks for comparison.
var roleRank = map[string]int{
	"viewer":  1,
	"analyst": 2,
	"admin":   3,
}

// hasRequiredRole returns true if the user's role meets or exceeds the minimum required role.
func hasRequiredRole(userRole, minRole string) bool {
	return roleRank[userRole] >= roleRank[minRole]
}

// extractBearerToken parses the Authorization header and returns the token string.
func extractBearerToken(r *http.Request) string {
	header := r.Header.Get("Authorization")
	if header == "" {
		return ""
	}

	parts := strings.SplitN(header, " ", 2)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "bearer") {
		return ""
	}

	return parts[1]
}
