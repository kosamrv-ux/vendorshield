package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/jmoiron/sqlx"
	"go.uber.org/zap"
	"golang.org/x/crypto/bcrypt"

	"github.com/kosamrv-ux/vendorshield/internal/domain"
	"github.com/kosamrv-ux/vendorshield/internal/middleware"
)

// AuthHandler handles authentication endpoints.
type AuthHandler struct {
	db        *sqlx.DB
	jwtSecret string
	tokenTTL  time.Duration
	log       *zap.Logger
}

// NewAuthHandler creates a new AuthHandler.
func NewAuthHandler(db *sqlx.DB, jwtSecret string, tokenTTL time.Duration, log *zap.Logger) *AuthHandler {
	return &AuthHandler{
		db:        db,
		jwtSecret: jwtSecret,
		tokenTTL:  tokenTTL,
		log:       log,
	}
}

// Login handles POST /api/v1/auth/login
func (h *AuthHandler) Login(w http.ResponseWriter, r *http.Request) {
	var in domain.LoginInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", "malformed JSON body")
		return
	}

	if in.Email == "" || in.Password == "" {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "email and password are required")
		return
	}

	user, err := h.findUserByEmail(r.Context(), in.Email)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			// Use the same error message for both "not found" and "wrong password"
			// to avoid user enumeration
			writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "invalid email or password")
			return
		}
		h.log.Error("login DB error", zap.Error(err), zap.String("email", in.Email))
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "authentication failed")
		return
	}

	if !user.IsActive {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "account is inactive")
		return
	}

	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(in.Password)); err != nil {
		// Intentional constant-time comparison — bcrypt handles timing safety
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "invalid email or password")
		return
	}

	tokenStr, err := h.issueToken(user)
	if err != nil {
		h.log.Error("failed to issue JWT", zap.Error(err))
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to issue token")
		return
	}

	// Update last_login_at asynchronously to not block the response
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := h.db.ExecContext(ctx,
			"UPDATE users SET last_login_at = now() WHERE id = $1", user.ID,
		); err != nil {
			h.log.Warn("failed to update last_login_at", zap.Error(err))
		}
	}()

	h.log.Info("user logged in",
		zap.String("user_id", user.ID.String()),
		zap.String("email", user.Email),
		zap.String("role", user.Role),
	)

	writeJSON(w, http.StatusOK, domain.LoginResponse{
		AccessToken: tokenStr,
		ExpiresIn:   int64(h.tokenTTL.Seconds()),
		TokenType:   "Bearer",
		User:        *user,
	})
}

// findUserByEmail retrieves a user by email address.
func (h *AuthHandler) findUserByEmail(ctx context.Context, email string) (*domain.User, error) {
	var u domain.User
	err := h.db.QueryRowxContext(ctx, `
		SELECT id, email, password_hash, role, is_active, last_login_at, created_at
		FROM users
		WHERE email = $1
	`, email).StructScan(&u)
	if err != nil {
		return nil, fmt.Errorf("findUserByEmail: %w", err)
	}

	return &u, nil
}

// issueToken creates a signed JWT for the given user.
func (h *AuthHandler) issueToken(u *domain.User) (string, error) {
	now := time.Now().UTC()
	claims := middleware.VendorShieldClaims{
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   u.ID.String(),
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(h.tokenTTL)),
			Issuer:    "vendorshield-api",
		},
		Email: u.Email,
		Role:  u.Role,
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := token.SignedString([]byte(h.jwtSecret))
	if err != nil {
		return "", fmt.Errorf("issueToken: %w", err)
	}

	return signed, nil
}
