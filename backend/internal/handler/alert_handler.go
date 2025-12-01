package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/kosamrv-ux/vendorshield/internal/domain"
	"github.com/kosamrv-ux/vendorshield/internal/middleware"
	"github.com/kosamrv-ux/vendorshield/internal/repository"
)

// AlertSvc is the interface the AlertHandler requires from the service layer.
type AlertSvc interface {
	ListAlerts(ctx context.Context, vendorID *uuid.UUID, status *domain.AlertStatus, page, perPage int) ([]domain.Alert, int, error)
	ListPolicies(ctx context.Context, vendorID *uuid.UUID) ([]domain.AlertPolicy, error)
	AcknowledgeAlert(ctx context.Context, alertID, userID uuid.UUID, note *string) (*domain.Alert, error)
}

// AlertHandler handles /api/v1/alerts and /api/v1/policies routes.
type AlertHandler struct {
	alerts AlertSvc
	log    *zap.Logger
}

// NewAlertHandler creates a new AlertHandler.
func NewAlertHandler(alerts AlertSvc, log *zap.Logger) *AlertHandler {
	return &AlertHandler{alerts: alerts, log: log}
}

// ListAlerts handles GET /api/v1/alerts
func (h *AlertHandler) ListAlerts(w http.ResponseWriter, r *http.Request) {
	page := 1
	perPage := 25

	if p := r.URL.Query().Get("page"); p != "" {
		if v, err := strconv.Atoi(p); err == nil && v > 0 {
			page = v
		}
	}
	if pp := r.URL.Query().Get("per_page"); pp != "" {
		if v, err := strconv.Atoi(pp); err == nil && v > 0 && v <= 100 {
			perPage = v
		}
	}

	var vendorID *uuid.UUID
	if vidStr := r.URL.Query().Get("vendor_id"); vidStr != "" {
		vid, err := uuid.Parse(vidStr)
		if err != nil {
			writeError(w, http.StatusBadRequest, "INVALID_REQUEST", "vendor_id must be a valid UUID")
			return
		}
		vendorID = &vid
	}

	var status *domain.AlertStatus
	if s := r.URL.Query().Get("status"); s != "" {
		st := domain.AlertStatus(s)
		status = &st
	}

	alerts, total, err := h.alerts.ListAlerts(r.Context(), vendorID, status, page, perPage)
	if err != nil {
		h.log.Error("list alerts failed", zap.Error(err))
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to list alerts")
		return
	}

	totalPages := (total + perPage - 1) / perPage
	writeJSON(w, http.StatusOK, middleware.PaginatedResponse[domain.Alert]{
		Data: alerts,
		Pagination: middleware.Pagination{
			Page:       page,
			PerPage:    perPage,
			Total:      total,
			TotalPages: totalPages,
		},
	})
}

// AcknowledgeAlert handles PUT /api/v1/alerts/:id/ack
func (h *AlertHandler) AcknowledgeAlert(w http.ResponseWriter, r *http.Request) {
	alertIDStr := chi.URLParam(r, "id")
	alertID, err := uuid.Parse(alertIDStr)
	if err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", "alert id must be a valid UUID")
		return
	}

	userID, ok := middleware.UserIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "not authenticated")
		return
	}

	var body struct {
		Note *string `json:"note"`
	}
	if r.ContentLength > 0 {
		_ = json.NewDecoder(r.Body).Decode(&body)
	}

	alert, err := h.alerts.AcknowledgeAlert(r.Context(), alertID, userID, body.Note)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			writeError(w, http.StatusNotFound, "ALERT_NOT_FOUND",
				"alert not found or already acknowledged")
			return
		}
		h.log.Error("acknowledge alert failed", zap.Error(err))
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to acknowledge alert")
		return
	}

	writeJSON(w, http.StatusOK, alert)
}

// ListPolicies handles GET /api/v1/policies
func (h *AlertHandler) ListPolicies(w http.ResponseWriter, r *http.Request) {
	var vendorID *uuid.UUID
	if vidStr := r.URL.Query().Get("vendor_id"); vidStr != "" {
		vid, err := uuid.Parse(vidStr)
		if err != nil {
			writeError(w, http.StatusBadRequest, "INVALID_REQUEST", "vendor_id must be a valid UUID")
			return
		}
		vendorID = &vid
	}

	policies, err := h.alerts.ListPolicies(r.Context(), vendorID)
	if err != nil {
		h.log.Error("list policies failed", zap.Error(err))
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to list policies")
		return
	}

	writeJSON(w, http.StatusOK, policies)
}
