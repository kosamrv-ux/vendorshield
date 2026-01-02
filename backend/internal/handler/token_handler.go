package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"

	"github.com/kosamrv-ux/vendorshield/internal/middleware"
)

const (
	// tokenBlacklistPrefix is the Redis key prefix for revoked JTIs.
	tokenBlacklistPrefix = "vs:blacklist:"
)

// TokenHandler handles token refresh and logout.
type TokenHandler struct {
	jwtSecret string
	tokenTTL  time.Duration
	cache     *redis.Client
	log       *zap.Logger
}

// NewTokenHandler creates a new TokenHandler.
func NewTokenHandler(jwtSecret string, tokenTTL time.Duration, cache *redis.Client, log *zap.Logger) *TokenHandler {
	return &TokenHandler{
		jwtSecret: jwtSecret,
		tokenTTL:  tokenTTL,
		cache:     cache,
		log:       log,
	}
}

// Refresh handles POST /api/v1/auth/refresh.
// Validates the current (still-valid) JWT and issues a new one with a refreshed expiry.
// The old token is added to the Redis blacklist so it cannot be reused.
func (h *TokenHandler) Refresh(w http.ResponseWriter, r *http.Request) {
	tokenStr := extractBearerToken(r)
	if tokenStr == "" {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "missing Authorization header")
		return
	}

	claims := &middleware.VendorShieldClaims{}
	token, err := jwt.ParseWithClaims(tokenStr, claims, func(t *jwt.Token) (interface{}, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, jwt.ErrSignatureInvalid
		}
		return []byte(h.jwtSecret), nil
	})
	if err != nil || !token.Valid {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "invalid or expired token")
		return
	}

	// Check if this token has already been revoked
	if h.isBlacklisted(r.Context(), claims.ID) {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "token has been revoked")
		return
	}

	// Blacklist the old token for the remainder of its validity window
	if err := h.blacklistToken(r.Context(), claims.ID, claims.ExpiresAt.Time); err != nil {
		h.log.Warn("failed to blacklist old token", zap.Error(err))
	}

	// Issue a new token reusing the same subject / email / role
	now := time.Now().UTC()
	newClaims := middleware.VendorShieldClaims{
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   claims.Subject,
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(h.tokenTTL)),
			Issuer:    "vendorshield-api",
		},
		Email: claims.Email,
		Role:  claims.Role,
	}

	newToken := jwt.NewWithClaims(jwt.SigningMethodHS256, newClaims)
	signed, err := newToken.SignedString([]byte(h.jwtSecret))
	if err != nil {
		h.log.Error("refresh: failed to sign token", zap.Error(err))
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "could not issue token")
		return
	}

	h.log.Info("token refreshed", zap.String("subject", claims.Subject))

	writeJSON(w, http.StatusOK, map[string]any{
		"access_token": signed,
		"expires_in":   int64(h.tokenTTL.Seconds()),
		"token_type":   "Bearer",
	})
}

// Logout handles POST /api/v1/auth/logout.
// Adds the current token's JTI to the Redis blacklist so it cannot be reused.
func (h *TokenHandler) Logout(w http.ResponseWriter, r *http.Request) {
	tokenStr := extractBearerToken(r)
	if tokenStr == "" {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "missing Authorization header")
		return
	}

	claims := &middleware.VendorShieldClaims{}
	token, err := jwt.ParseWithClaims(tokenStr, claims, func(t *jwt.Token) (interface{}, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, jwt.ErrSignatureInvalid
		}
		return []byte(h.jwtSecret), nil
	})
	if err != nil || !token.Valid {
		// Still succeed — the token is already invalid
		writeJSON(w, http.StatusOK, map[string]string{"message": "logged out"})
		return
	}

	if err := h.blacklistToken(r.Context(), claims.ID, claims.ExpiresAt.Time); err != nil {
		h.log.Warn("logout: could not blacklist token", zap.Error(err), zap.String("jti", claims.ID))
	}

	h.log.Info("user logged out", zap.String("subject", claims.Subject))
	writeJSON(w, http.StatusOK, map[string]string{"message": "logged out"})
}

// Me handles GET /api/v1/auth/me — returns the current user's identity from the token.
func (h *TokenHandler) Me(w http.ResponseWriter, r *http.Request) {
	// User identity was injected into context by the Auth middleware
	userID, ok := middleware.UserIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}
	role, _ := middleware.UserRoleFromContext(r.Context())

	writeJSON(w, http.StatusOK, map[string]any{
		"user_id": userID,
		"role":    role,
	})
}

// isBlacklisted checks whether a JTI is present in the token blacklist.
func (h *TokenHandler) isBlacklisted(ctx context.Context, jti string) bool {
	if jti == "" {
		return false
	}
	key := fmt.Sprintf("%s%s", tokenBlacklistPrefix, jti)
	exists, err := h.cache.Exists(ctx, key).Result()
	return err == nil && exists > 0
}

// blacklistToken inserts the JTI into Redis with a TTL equal to the token's remaining lifetime.
func (h *TokenHandler) blacklistToken(ctx context.Context, jti string, expiresAt time.Time) error {
	if jti == "" {
		return nil
	}
	ttl := time.Until(expiresAt)
	if ttl <= 0 {
		return nil // already expired, nothing to do
	}
	key := fmt.Sprintf("%s%s", tokenBlacklistPrefix, jti)
	return h.cache.Set(ctx, key, "1", ttl).Err()
}

// RefreshInput allows alternative JSON body-based refresh (for SPAs that can't set headers easily).
type RefreshInput struct {
	Token string `json:"token"`
}

// ParseRefreshBody reads a JSON body refresh request, falling back to the Authorization header.
func parseRefreshBody(r *http.Request) (string, bool) {
	var in RefreshInput
	if err := json.NewDecoder(r.Body).Decode(&in); err == nil && in.Token != "" {
		return in.Token, true
	}
	return "", false
}
