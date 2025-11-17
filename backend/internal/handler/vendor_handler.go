// Package handler contains VendorShield's HTTP request handlers.
// Each handler struct depends on a service interface, keeping it testable
// without a live database or cache.
package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/kosamrv-ux/vendorshield/internal/domain"
	"github.com/kosamrv-ux/vendorshield/internal/middleware"
	"github.com/kosamrv-ux/vendorshield/internal/repository"
)

// VendorSvc is the interface the VendorHandler requires from the service layer.
type VendorSvc interface {
	List(ctx context.Context, f domain.VendorFilter) ([]domain.VendorWithScore, int, error)
	GetByID(ctx context.Context, id uuid.UUID) (*domain.VendorWithScore, error)
	Create(ctx context.Context, in domain.CreateVendorInput) (*domain.Vendor, error)
	Update(ctx context.Context, id uuid.UUID, in domain.UpdateVendorInput) (*domain.Vendor, error)
	Delete(ctx context.Context, id uuid.UUID) error
}

// ScoreSvc is the interface the VendorHandler requires for score operations.
type ScoreSvc interface {
	GetCurrentScore(ctx context.Context, vendorID uuid.UUID) (*domain.RiskScore, error)
	GetHistory(ctx context.Context, vendorID uuid.UUID, from, to time.Time, interval string) (*domain.ScoreHistory, error)
}

// VendorHandler handles all /api/v1/vendors routes.
type VendorHandler struct {
	vendors VendorSvc
	scores  ScoreSvc
	log     *zap.Logger
}

// NewVendorHandler creates a new VendorHandler.
func NewVendorHandler(vendors VendorSvc, scores ScoreSvc, log *zap.Logger) *VendorHandler {
	return &VendorHandler{
		vendors: vendors,
		scores:  scores,
		log:     log,
	}
}

// List handles GET /api/v1/vendors
// Query params: page, per_page, tier, is_active, q
func (h *VendorHandler) List(w http.ResponseWriter, r *http.Request) {
	f := domain.DefaultVendorFilter()

	if pageStr := r.URL.Query().Get("page"); pageStr != "" {
		page, err := strconv.Atoi(pageStr)
		if err != nil || page < 1 {
			writeError(w, http.StatusBadRequest, "INVALID_REQUEST", "page must be a positive integer")
			return
		}
		f.Page = page
	}

	if perPageStr := r.URL.Query().Get("per_page"); perPageStr != "" {
		pp, err := strconv.Atoi(perPageStr)
		if err != nil || pp < 1 || pp > 100 {
			writeError(w, http.StatusBadRequest, "INVALID_REQUEST", "per_page must be between 1 and 100")
			return
		}
		f.PerPage = pp
	}

	if tierStr := r.URL.Query().Get("tier"); tierStr != "" {
		t, err := strconv.Atoi(tierStr)
		if err != nil || t < 1 || t > 3 {
			writeError(w, http.StatusBadRequest, "INVALID_REQUEST", "tier must be 1, 2, or 3")
			return
		}
		tier := domain.VendorTier(t)
		f.Tier = &tier
	}

	if q := r.URL.Query().Get("q"); q != "" {
		f.Search = q
	}

	if isActiveStr := r.URL.Query().Get("is_active"); isActiveStr != "" {
		isActive, err := strconv.ParseBool(isActiveStr)
		if err != nil {
			writeError(w, http.StatusBadRequest, "INVALID_REQUEST", "is_active must be true or false")
			return
		}
		f.IsActive = &isActive
	}

	vendors, total, err := h.vendors.List(r.Context(), f)
	if err != nil {
		h.log.Error("vendor list failed", zap.Error(err))
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to list vendors")
		return
	}

	totalPages := (total + f.PerPage - 1) / f.PerPage

	writeJSON(w, http.StatusOK, middleware.PaginatedResponse[domain.VendorWithScore]{
		Data: vendors,
		Pagination: middleware.Pagination{
			Page:       f.Page,
			PerPage:    f.PerPage,
			Total:      total,
			TotalPages: totalPages,
		},
	})
}

// Get handles GET /api/v1/vendors/:id
func (h *VendorHandler) Get(w http.ResponseWriter, r *http.Request) {
	id, err := parseVendorID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
		return
	}

	vendor, err := h.vendors.GetByID(r.Context(), id)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			writeError(w, http.StatusNotFound, "VENDOR_NOT_FOUND",
				"vendor with id '"+id.String()+"' not found")
			return
		}
		h.log.Error("vendor get failed", zap.Error(err), zap.String("vendor_id", id.String()))
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to retrieve vendor")
		return
	}

	writeJSON(w, http.StatusOK, vendor)
}

// Create handles POST /api/v1/vendors
func (h *VendorHandler) Create(w http.ResponseWriter, r *http.Request) {
	var in domain.CreateVendorInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", "malformed JSON body")
		return
	}

	if err := validateCreateVendorInput(in); err != nil {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
		return
	}

	vendor, err := h.vendors.Create(r.Context(), in)
	if err != nil {
		if errors.Is(err, repository.ErrSlugConflict) {
			writeError(w, http.StatusConflict, "CONFLICT",
				"a vendor with this slug already exists")
			return
		}
		h.log.Error("vendor create failed", zap.Error(err))
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to create vendor")
		return
	}

	h.log.Info("vendor created",
		zap.String("vendor_id", vendor.ID.String()),
		zap.String("slug", vendor.Slug),
	)

	writeJSON(w, http.StatusCreated, vendor)
}

// Update handles PUT /api/v1/vendors/:id
func (h *VendorHandler) Update(w http.ResponseWriter, r *http.Request) {
	id, err := parseVendorID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
		return
	}

	var in domain.UpdateVendorInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", "malformed JSON body")
		return
	}

	vendor, err := h.vendors.Update(r.Context(), id, in)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			writeError(w, http.StatusNotFound, "VENDOR_NOT_FOUND",
				"vendor with id '"+id.String()+"' not found")
			return
		}
		h.log.Error("vendor update failed", zap.Error(err), zap.String("vendor_id", id.String()))
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to update vendor")
		return
	}

	writeJSON(w, http.StatusOK, vendor)
}

// Delete handles DELETE /api/v1/vendors/:id
// Performs a soft delete (sets is_active=false).
func (h *VendorHandler) Delete(w http.ResponseWriter, r *http.Request) {
	id, err := parseVendorID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
		return
	}

	if err := h.vendors.Delete(r.Context(), id); err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			writeError(w, http.StatusNotFound, "VENDOR_NOT_FOUND",
				"vendor with id '"+id.String()+"' not found")
			return
		}
		h.log.Error("vendor delete failed", zap.Error(err), zap.String("vendor_id", id.String()))
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to delete vendor")
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// GetScore handles GET /api/v1/vendors/:id/score
func (h *VendorHandler) GetScore(w http.ResponseWriter, r *http.Request) {
	id, err := parseVendorID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
		return
	}

	score, err := h.scores.GetCurrentScore(r.Context(), id)
	if err != nil {
		if errors.Is(err, repository.ErrNotFound) {
			writeError(w, http.StatusNotFound, "SCORE_NOT_FOUND",
				"no score computed yet for vendor '"+id.String()+"'")
			return
		}
		h.log.Error("get score failed", zap.Error(err), zap.String("vendor_id", id.String()))
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to retrieve score")
		return
	}

	writeJSON(w, http.StatusOK, score)
}

// GetScoreHistory handles GET /api/v1/vendors/:id/history
func (h *VendorHandler) GetScoreHistory(w http.ResponseWriter, r *http.Request) {
	id, err := parseVendorID(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
		return
	}

	// Default: last 30 days at 1h interval
	to := time.Now().UTC()
	from := to.Add(-30 * 24 * time.Hour)
	interval := "1h"

	if fromStr := r.URL.Query().Get("from"); fromStr != "" {
		from, err = time.Parse(time.RFC3339, fromStr)
		if err != nil {
			writeError(w, http.StatusBadRequest, "INVALID_REQUEST", "from must be RFC3339 format")
			return
		}
	}

	if toStr := r.URL.Query().Get("to"); toStr != "" {
		to, err = time.Parse(time.RFC3339, toStr)
		if err != nil {
			writeError(w, http.StatusBadRequest, "INVALID_REQUEST", "to must be RFC3339 format")
			return
		}
	}

	if iStr := r.URL.Query().Get("interval"); iStr != "" {
		if iStr != "15m" && iStr != "1h" && iStr != "1d" {
			writeError(w, http.StatusBadRequest, "INVALID_REQUEST", "interval must be one of: 15m, 1h, 1d")
			return
		}
		interval = iStr
	}

	history, err := h.scores.GetHistory(r.Context(), id, from, to, interval)
	if err != nil {
		h.log.Error("get score history failed", zap.Error(err), zap.String("vendor_id", id.String()))
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to retrieve score history")
		return
	}

	writeJSON(w, http.StatusOK, history)
}

// ── Helpers ─────────────────────────────────────────────────────────────────

func parseVendorID(r *http.Request) (uuid.UUID, error) {
	idStr := chi.URLParam(r, "id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		return uuid.Nil, errors.New("id must be a valid UUID")
	}

	return id, nil
}

func validateCreateVendorInput(in domain.CreateVendorInput) error {
	if in.Name == "" {
		return errors.New("name is required")
	}
	if in.WebsiteURL == "" {
		return errors.New("website_url is required")
	}
	if in.PrimaryDomain == "" {
		return errors.New("primary_domain is required")
	}

	return nil
}

func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, middleware.APIError{
		Error: middleware.APIErrorDetail{
			Code:    code,
			Message: message,
		},
	})
}
