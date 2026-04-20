package handler

import (
	"context"
	"encoding/json"
	"net/http"

	"go.uber.org/zap"

	"github.com/kosamrv-ux/vendorshield/internal/domain"
	"github.com/kosamrv-ux/vendorshield/internal/httputil"
	"github.com/kosamrv-ux/vendorshield/internal/middleware"
)

// OrgSvc is the service interface required by OrgHandler.
type OrgSvc interface {
	Create(ctx context.Context, in domain.CreateOrgInput) (*domain.Organization, error)
	List(ctx context.Context) ([]domain.Organization, error)
}

// OrgHandler handles /api/v1/orgs routes (admin-only).
type OrgHandler struct {
	orgs OrgSvc
	log  *zap.Logger
}

// NewOrgHandler creates a new OrgHandler.
func NewOrgHandler(orgs OrgSvc, log *zap.Logger) *OrgHandler {
	return &OrgHandler{orgs: orgs, log: log}
}

// GetCurrentOrg handles GET /api/v1/org — returns the caller's organization.
func (h *OrgHandler) GetCurrentOrg(w http.ResponseWriter, r *http.Request) {
	octx, ok := middleware.OrgFromContext(r.Context())
	if !ok {
		httputil.WriteError(w, http.StatusUnauthorized, "no org context")
		return
	}
	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"org_id": octx.OrgID,
		"plan":   octx.Plan,
	})
}

// Create handles POST /api/v1/admin/orgs — provisions a new tenant.
func (h *OrgHandler) Create(w http.ResponseWriter, r *http.Request) {
	var in domain.CreateOrgInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		httputil.WriteError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	org, err := h.orgs.Create(r.Context(), in)
	if err != nil {
		h.log.Error("org create failed", zap.Error(err))
		httputil.WriteError(w, http.StatusInternalServerError, "failed to create organization")
		return
	}

	httputil.WriteJSON(w, http.StatusCreated, org)
}

// List handles GET /api/v1/admin/orgs — lists all orgs (superadmin only).
func (h *OrgHandler) List(w http.ResponseWriter, r *http.Request) {
	orgs, err := h.orgs.List(r.Context())
	if err != nil {
		h.log.Error("org list failed", zap.Error(err))
		httputil.WriteError(w, http.StatusInternalServerError, "failed to list organizations")
		return
	}

	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"organizations": orgs,
		"count":         len(orgs),
	})
}
