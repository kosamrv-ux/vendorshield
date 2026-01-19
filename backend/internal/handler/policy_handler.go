package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/kosamrv-ux/vendorshield/internal/domain"
)

// PolicyRepository manages alert policy persistence.
type PolicyRepository interface {
	ListPolicies(ctx context.Context, vendorID *uuid.UUID) ([]domain.AlertPolicy, error)
	GetPolicy(ctx context.Context, id uuid.UUID) (*domain.AlertPolicy, error)
	CreatePolicy(ctx context.Context, p domain.AlertPolicy) error
	UpdatePolicy(ctx context.Context, p domain.AlertPolicy) error
	DeletePolicy(ctx context.Context, id uuid.UUID) error
}

// PolicyHandler handles CRUD for alert policies.
type PolicyHandler struct {
	repo PolicyRepository
	log  *zap.Logger
}

// NewPolicyHandler creates a new PolicyHandler.
func NewPolicyHandler(repo PolicyRepository, log *zap.Logger) *PolicyHandler {
	return &PolicyHandler{repo: repo, log: log}
}

// CreatePolicyInput is the request body for creating a new policy.
type CreatePolicyInput struct {
	VendorID       *string              `json:"vendor_id,omitempty"`
	Name           string               `json:"name"`
	PolicyType     domain.PolicyType    `json:"policy_type"`
	Metric         domain.AlertMetric   `json:"metric"`
	ThresholdValue *float64             `json:"threshold_value,omitempty"`
	Channels       []domain.AlertChannel `json:"channels"`
	IsEnabled      bool                 `json:"is_enabled"`
}

// CreatePolicy handles POST /api/v1/alerts/policies
func (h *PolicyHandler) CreatePolicy(w http.ResponseWriter, r *http.Request) {
	var in CreatePolicyInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", "malformed JSON body")
		return
	}

	if in.Name == "" {
		writeError(w, http.StatusUnprocessableEntity, "VALIDATION_ERROR", "name is required")
		return
	}
	if len(in.Channels) == 0 {
		writeError(w, http.StatusUnprocessableEntity, "VALIDATION_ERROR",
			"at least one notification channel is required")
		return
	}

	// Validate channel configuration
	for _, ch := range in.Channels {
		if err := validateChannel(ch); err != nil {
			writeError(w, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err.Error())
			return
		}
	}

	channelsJSON, err := json.Marshal(in.Channels)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to serialize channels")
		return
	}

	policy := domain.AlertPolicy{
		ID:           uuid.New(),
		Name:         in.Name,
		PolicyType:   in.PolicyType,
		Metric:       in.Metric,
		ThresholdValue: in.ThresholdValue,
		ChannelsJSON: string(channelsJSON),
		Channels:     in.Channels,
		IsEnabled:    in.IsEnabled,
	}

	if in.VendorID != nil {
		vid, err := uuid.Parse(*in.VendorID)
		if err != nil {
			writeError(w, http.StatusBadRequest, "INVALID_ID", "invalid vendor_id")
			return
		}
		policy.VendorID = &vid
	}

	if err := h.repo.CreatePolicy(r.Context(), policy); err != nil {
		h.log.Error("CreatePolicy: insert failed", zap.Error(err))
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to create policy")
		return
	}

	writeJSON(w, http.StatusCreated, policy)
}

// GetPolicy handles GET /api/v1/alerts/policies/{id}
func (h *PolicyHandler) GetPolicy(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_ID", "policy id must be a valid UUID")
		return
	}

	policy, err := h.repo.GetPolicy(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "policy not found")
		return
	}

	writeJSON(w, http.StatusOK, policy)
}

// DeletePolicy handles DELETE /api/v1/alerts/policies/{id}
func (h *PolicyHandler) DeletePolicy(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_ID", "policy id must be a valid UUID")
		return
	}

	if err := h.repo.DeletePolicy(r.Context(), id); err != nil {
		h.log.Error("DeletePolicy: delete failed", zap.Error(err), zap.String("id", id.String()))
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to delete policy")
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// validateChannel ensures a channel has the required fields for its type.
func validateChannel(ch domain.AlertChannel) error {
	switch ch.Type {
	case "slack":
		if ch.WebhookURL == "" {
			return fmt.Errorf("slack channel requires a webhook_url")
		}
	case "pagerduty":
		if ch.RoutingKey == "" {
			return fmt.Errorf("pagerduty channel requires a routing_key")
		}
	case "email":
		if ch.Email == "" {
			return fmt.Errorf("email channel requires an email address")
		}
	default:
		return fmt.Errorf("unknown channel type: %q (must be slack, pagerduty, or email)", ch.Type)
	}
	return nil
}
