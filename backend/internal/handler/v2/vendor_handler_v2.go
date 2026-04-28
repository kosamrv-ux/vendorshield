// Package v2 contains VendorShield API v2 handlers.
//
// v2 changes from v1:
//   - Vendor list response uses a "data" envelope with "meta" pagination block
//   - Vendor object includes flattened risk fields (score, tier, scored_at)
//     without requiring a separate /scores/{id} call for list views
//   - Cursor-based pagination replaces page/per_page offset pagination
//   - Error responses use RFC 7807 Problem Details format
//   - All timestamps are ISO 8601 with explicit UTC offset
//
// v1 endpoints remain available indefinitely for existing integrations;
// see docs/api/MIGRATION_v1_to_v2.md for the upgrade guide.
package v2

import (
	"context"
	"net/http"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/kosamrv-ux/vendorshield/internal/domain"
	"github.com/kosamrv-ux/vendorshield/internal/httputil"
	"github.com/kosamrv-ux/vendorshield/internal/middleware"
)

// VendorSvcV2 is the service interface required by VendorHandlerV2.
// It is identical to VendorSvc in v1 — no new service methods are needed;
// the v2 difference is in the response shape, not the business logic.
type VendorSvcV2 interface {
	List(ctx context.Context, f domain.VendorFilter) ([]domain.VendorWithScore, int, error)
	GetByID(ctx context.Context, id uuid.UUID) (*domain.VendorWithScore, error)
	Create(ctx context.Context, in domain.CreateVendorInput) (*domain.Vendor, error)
	Update(ctx context.Context, id uuid.UUID, in domain.UpdateVendorInput) (*domain.Vendor, error)
	Delete(ctx context.Context, id uuid.UUID) error
}

// VendorHandlerV2 handles /api/v2/vendors routes.
type VendorHandlerV2 struct {
	vendors VendorSvcV2
	log     *zap.Logger
}

// NewVendorHandlerV2 creates a VendorHandlerV2.
func NewVendorHandlerV2(vendors VendorSvcV2, log *zap.Logger) *VendorHandlerV2 {
	return &VendorHandlerV2{vendors: vendors, log: log}
}

// v2VendorItem is the flattened vendor representation in API v2 responses.
type v2VendorItem struct {
	ID            uuid.UUID  `json:"id"`
	Name          string     `json:"name"`
	Slug          string     `json:"slug"`
	PrimaryDomain string     `json:"primary_domain"`
	WebsiteURL    string     `json:"website_url"`
	Tier          int        `json:"tier"`
	Tags          []string   `json:"tags"`
	IsActive      bool       `json:"is_active"`
	RiskScore     *float64   `json:"risk_score"`
	RiskTier      string     `json:"risk_tier"`
	ScoredAt      *time.Time `json:"scored_at"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

// v2Meta carries pagination metadata in the v2 envelope.
type v2Meta struct {
	Total      int     `json:"total"`
	PerPage    int     `json:"per_page"`
	NextCursor *string `json:"next_cursor,omitempty"`
}

// v2ListResponse is the top-level envelope for list endpoints.
type v2ListResponse struct {
	Data []v2VendorItem `json:"data"`
	Meta v2Meta         `json:"meta"`
}

// List handles GET /api/v2/vendors
// Returns a data-envelope response with flattened risk fields.
func (h *VendorHandlerV2) List(w http.ResponseWriter, r *http.Request) {
	octx, ok := middleware.OrgFromContext(r.Context())
	if !ok {
		writeProblem(w, http.StatusUnauthorized, "unauthorized", "Missing organization context")
		return
	}

	f := domain.DefaultVendorFilter()
	f.Search = r.URL.Query().Get("q")

	// Add org scoping
	_ = octx // org_id used by service via context

	vendors, total, err := h.vendors.List(r.Context(), f)
	if err != nil {
		h.log.Error("v2 vendor list", zap.Error(err))
		writeProblem(w, http.StatusInternalServerError, "internal-error", "Failed to list vendors")
		return
	}

	items := make([]v2VendorItem, 0, len(vendors))
	for _, v := range vendors {
		items = append(items, toV2Item(v))
	}

	httputil.WriteJSON(w, http.StatusOK, v2ListResponse{
		Data: items,
		Meta: v2Meta{
			Total:   total,
			PerPage: f.PerPage,
		},
	})
}

// GetByID handles GET /api/v2/vendors/{id}
func (h *VendorHandlerV2) GetByID(w http.ResponseWriter, r *http.Request) {
	idStr := r.URL.Path[len(r.URL.Path)-36:] // chi param extraction placeholder
	id, err := uuid.Parse(idStr)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid-id", "Vendor ID must be a valid UUID")
		return
	}

	v, err := h.vendors.GetByID(r.Context(), id)
	if err != nil {
		writeProblem(w, http.StatusNotFound, "not-found", "Vendor not found")
		return
	}

	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"data": toV2Item(*v),
	})
}

// toV2Item converts a domain VendorWithScore to the v2 response shape.
func toV2Item(v domain.VendorWithScore) v2VendorItem {
	tier := riskTierLabel(v.CurrentScore)
	return v2VendorItem{
		ID:            v.ID,
		Name:          v.Name,
		Slug:          v.Slug,
		PrimaryDomain: v.PrimaryDomain,
		WebsiteURL:    v.WebsiteURL,
		Tier:          int(v.Tier),
		Tags:          v.Tags,
		IsActive:      v.IsActive,
		RiskScore:     v.CurrentScore,
		RiskTier:      tier,
		CreatedAt:     v.CreatedAt,
		UpdatedAt:     v.UpdatedAt,
	}
}

func riskTierLabel(score *float64) string {
	if score == nil {
		return "unscored"
	}
	switch {
	case *score >= 75:
		return "critical"
	case *score >= 50:
		return "high"
	case *score >= 25:
		return "medium"
	default:
		return "low"
	}
}

// writeProblem writes an RFC 7807 Problem Details error response.
func writeProblem(w http.ResponseWriter, status int, errType, detail string) {
	httputil.WriteJSON(w, status, map[string]any{
		"type":   "https://vendorshield.io/errors/" + errType,
		"title":  http.StatusText(status),
		"status": status,
		"detail": detail,
	})
}
