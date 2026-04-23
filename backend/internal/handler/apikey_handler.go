package handler

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/kosamrv-ux/vendorshield/internal/httputil"
	"github.com/kosamrv-ux/vendorshield/internal/middleware"
	"github.com/kosamrv-ux/vendorshield/internal/service"
)

// APIKeySvc is the service interface for APIKeyHandler.
type APIKeySvc interface {
	Create(ctx context.Context, orgID, createdBy uuid.UUID, in service.CreateAPIKeyInput) (*service.APIKey, string, error)
	List(ctx context.Context, orgID uuid.UUID) ([]service.APIKey, error)
	Revoke(ctx context.Context, orgID, keyID, revokedBy uuid.UUID) error
	Rotate(ctx context.Context, orgID, keyID, rotatedBy uuid.UUID) (*service.APIKey, string, error)
}

// APIKeyHandler handles /api/v1/api-keys routes.
type APIKeyHandler struct {
	keys APIKeySvc
	log  *zap.Logger
}

// NewAPIKeyHandler creates an APIKeyHandler.
func NewAPIKeyHandler(keys APIKeySvc, log *zap.Logger) *APIKeyHandler {
	return &APIKeyHandler{keys: keys, log: log}
}

// List handles GET /api/v1/api-keys
func (h *APIKeyHandler) List(w http.ResponseWriter, r *http.Request) {
	octx, _ := middleware.OrgFromContext(r.Context())
	keys, err := h.keys.List(r.Context(), octx.OrgID)
	if err != nil {
		httputil.WriteError(w, http.StatusInternalServerError, "failed to list api keys")
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"api_keys": keys, "count": len(keys)})
}

// Create handles POST /api/v1/api-keys
func (h *APIKeyHandler) Create(w http.ResponseWriter, r *http.Request) {
	octx, _ := middleware.OrgFromContext(r.Context())
	userID := mustUserIDFromContext(r.Context())

	var in service.CreateAPIKeyInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	key, plaintext, err := h.keys.Create(r.Context(), octx.OrgID, userID, in)
	if err != nil {
		h.log.Error("api key create", zap.Error(err))
		httputil.WriteError(w, http.StatusInternalServerError, "failed to create api key")
		return
	}

	httputil.WriteJSON(w, http.StatusCreated, map[string]any{
		"api_key":    key,
		"key":        plaintext,
		"note":       "Store this key securely — it will not be shown again.",
	})
}

// Revoke handles DELETE /api/v1/api-keys/{id}
func (h *APIKeyHandler) Revoke(w http.ResponseWriter, r *http.Request) {
	octx, _ := middleware.OrgFromContext(r.Context())
	userID := mustUserIDFromContext(r.Context())

	keyID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, "invalid key id")
		return
	}

	if err := h.keys.Revoke(r.Context(), octx.OrgID, keyID, userID); err != nil {
		httputil.WriteError(w, http.StatusNotFound, "api key not found or already revoked")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Rotate handles POST /api/v1/api-keys/{id}/rotate
func (h *APIKeyHandler) Rotate(w http.ResponseWriter, r *http.Request) {
	octx, _ := middleware.OrgFromContext(r.Context())
	userID := mustUserIDFromContext(r.Context())

	keyID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, "invalid key id")
		return
	}

	newKey, plaintext, err := h.keys.Rotate(r.Context(), octx.OrgID, keyID, userID)
	if err != nil {
		h.log.Error("api key rotate", zap.Error(err))
		httputil.WriteError(w, http.StatusInternalServerError, "failed to rotate api key")
		return
	}

	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"api_key": newKey,
		"key":     plaintext,
		"note":    "Old key has been revoked. Store the new key securely.",
	})
}

// mustUserIDFromContext extracts the user UUID from auth claims.
func mustUserIDFromContext(ctx context.Context) uuid.UUID {
	claims, _ := middleware.ClaimsFromContext(ctx)
	if sub, ok := claims["sub"].(string); ok {
		if id, err := uuid.Parse(sub); err == nil {
			return id
		}
	}
	return uuid.Nil
}
