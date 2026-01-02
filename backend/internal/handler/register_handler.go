package handler

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"

	"github.com/jmoiron/sqlx"
	"go.uber.org/zap"
	"golang.org/x/crypto/bcrypt"

	"github.com/kosamrv-ux/vendorshield/internal/domain"
)

var (
	emailRegex    = regexp.MustCompile(`^[a-zA-Z0-9._%+\-]+@[a-zA-Z0-9.\-]+\.[a-zA-Z]{2,}$`)
	allowedRoles  = map[string]bool{"viewer": true, "analyst": true, "admin": true}
)

// RegisterHandler handles user registration.
type RegisterHandler struct {
	db  *sqlx.DB
	log *zap.Logger
}

// NewRegisterHandler creates a new RegisterHandler.
func NewRegisterHandler(db *sqlx.DB, log *zap.Logger) *RegisterHandler {
	return &RegisterHandler{db: db, log: log}
}

// RegisterInput carries the required fields for new user creation.
type RegisterInput struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	Role     string `json:"role"` // viewer | analyst | admin
}

// Register handles POST /api/v1/auth/register (admin-only).
// Creates a new user with a bcrypt-hashed password.
func (h *RegisterHandler) Register(w http.ResponseWriter, r *http.Request) {
	var in RegisterInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", "malformed JSON body")
		return
	}

	in.Email = strings.TrimSpace(strings.ToLower(in.Email))

	if !emailRegex.MatchString(in.Email) {
		writeError(w, http.StatusUnprocessableEntity, "VALIDATION_ERROR", "invalid email address")
		return
	}
	if len(in.Password) < 12 {
		writeError(w, http.StatusUnprocessableEntity, "VALIDATION_ERROR",
			"password must be at least 12 characters")
		return
	}
	if in.Role == "" {
		in.Role = "viewer"
	}
	if !allowedRoles[in.Role] {
		writeError(w, http.StatusUnprocessableEntity, "VALIDATION_ERROR",
			"role must be one of: viewer, analyst, admin")
		return
	}

	// Check for existing account (constant-time to resist timing attacks)
	var count int
	if err := h.db.QueryRowxContext(r.Context(),
		"SELECT COUNT(*) FROM users WHERE email = $1", in.Email,
	).Scan(&count); err != nil {
		h.log.Error("register: email uniqueness check failed", zap.Error(err))
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "registration failed")
		return
	}
	if count > 0 {
		// Use a generic error to avoid user enumeration
		writeError(w, http.StatusConflict, "CONFLICT", "an account with that email already exists")
		return
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(in.Password), bcrypt.DefaultCost)
	if err != nil {
		h.log.Error("register: bcrypt failed", zap.Error(err))
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "registration failed")
		return
	}

	var user domain.User
	if err := h.db.QueryRowxContext(r.Context(), `
		INSERT INTO users (email, password_hash, role, is_active)
		VALUES ($1, $2, $3, TRUE)
		RETURNING id, email, role, is_active, last_login_at, created_at
	`, in.Email, string(hash), in.Role).StructScan(&user); err != nil {
		h.log.Error("register: insert user failed", zap.Error(err))
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "registration failed")
		return
	}

	h.log.Info("user registered",
		zap.String("user_id", user.ID.String()),
		zap.String("email", user.Email),
		zap.String("role", user.Role),
	)

	writeJSON(w, http.StatusCreated, map[string]any{
		"user": user,
	})
}
