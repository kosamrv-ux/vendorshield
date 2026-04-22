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

// WebhookSvc is the service interface required by WebhookHandler.
type WebhookSvc interface {
	Create(ctx context.Context, orgID uuid.UUID, in service.CreateWebhookInput) (*service.WebhookSubscription, string, error)
	List(ctx context.Context, orgID uuid.UUID) ([]service.WebhookSubscription, error)
	Delete(ctx context.Context, orgID, subID uuid.UUID) error
}

// WebhookHandler handles /api/v1/webhooks routes.
type WebhookHandler struct {
	webhooks WebhookSvc
	log      *zap.Logger
}

// NewWebhookHandler creates a WebhookHandler.
func NewWebhookHandler(webhooks WebhookSvc, log *zap.Logger) *WebhookHandler {
	return &WebhookHandler{webhooks: webhooks, log: log}
}

// List handles GET /api/v1/webhooks
func (h *WebhookHandler) List(w http.ResponseWriter, r *http.Request) {
	octx, _ := middleware.OrgFromContext(r.Context())
	subs, err := h.webhooks.List(r.Context(), octx.OrgID)
	if err != nil {
		h.log.Error("webhook list", zap.Error(err))
		httputil.WriteError(w, http.StatusInternalServerError, "failed to list webhooks")
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{"webhooks": subs, "count": len(subs)})
}

// Create handles POST /api/v1/webhooks
func (h *WebhookHandler) Create(w http.ResponseWriter, r *http.Request) {
	octx, _ := middleware.OrgFromContext(r.Context())

	var in service.CreateWebhookInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	sub, secret, err := h.webhooks.Create(r.Context(), octx.OrgID, in)
	if err != nil {
		h.log.Error("webhook create", zap.Error(err))
		httputil.WriteError(w, http.StatusInternalServerError, "failed to create webhook")
		return
	}

	// The signing secret is returned only once — the caller must save it.
	httputil.WriteJSON(w, http.StatusCreated, map[string]any{
		"webhook":        sub,
		"signing_secret": secret,
		"note":           "Save this secret — it will not be shown again.",
	})
}

// Delete handles DELETE /api/v1/webhooks/{id}
func (h *WebhookHandler) Delete(w http.ResponseWriter, r *http.Request) {
	octx, _ := middleware.OrgFromContext(r.Context())

	idStr := chi.URLParam(r, "id")
	subID, err := uuid.Parse(idStr)
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, "invalid webhook id")
		return
	}

	if err := h.webhooks.Delete(r.Context(), octx.OrgID, subID); err != nil {
		h.log.Error("webhook delete", zap.Error(err))
		httputil.WriteError(w, http.StatusInternalServerError, "failed to delete webhook")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
