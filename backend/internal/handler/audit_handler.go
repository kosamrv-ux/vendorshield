// Package handler — audit_handler.go exposes the audit log query API for
// enterprise customers. Audit logs are append-only records of all mutating
// operations in the system (created by AuditHTTP middleware).
//
// Endpoints:
//   GET /api/v1/audit              — paginated audit log for caller's org
//   GET /api/v1/audit/export       — CSV export of audit log (rate-limited)
package handler

import (
	"context"
	"encoding/csv"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/kosamrv-ux/vendorshield/internal/httputil"
	"github.com/kosamrv-ux/vendorshield/internal/middleware"
)

// AuditEntry is the query-side representation of an audit log row.
type AuditEntry struct {
	ID           uuid.UUID  `db:"id"            json:"id"`
	Timestamp    time.Time  `db:"timestamp"     json:"timestamp"`
	ActorEmail   *string    `db:"actor_email"   json:"actor_email,omitempty"`
	ActorRole    *string    `db:"actor_role"    json:"actor_role,omitempty"`
	Action       string     `db:"action"        json:"action"`
	ResourceType string     `db:"resource_type" json:"resource_type"`
	ResourceID   *string    `db:"resource_id"   json:"resource_id,omitempty"`
	ResourceName *string    `db:"resource_name" json:"resource_name,omitempty"`
	Outcome      string     `db:"outcome"       json:"outcome"`
	StatusCode   *int       `db:"status_code"   json:"status_code,omitempty"`
	IPAddress    *string    `db:"ip_address"    json:"ip_address,omitempty"`
}

// AuditQuerySvc is the service interface required by AuditHandler.
type AuditQuerySvc interface {
	QueryAuditLog(ctx context.Context, orgID uuid.UUID, filter AuditFilter) ([]AuditEntry, int, error)
}

// AuditFilter carries query parameters for the audit log viewer.
type AuditFilter struct {
	Action       string
	ActorEmail   string
	ResourceType string
	Outcome      string
	From         time.Time
	To           time.Time
	Page         int
	PerPage      int
}

// AuditHandler handles audit log read endpoints.
type AuditHandler struct {
	svc AuditQuerySvc
	log *zap.Logger
}

// NewAuditHandler creates an AuditHandler.
func NewAuditHandler(svc AuditQuerySvc, log *zap.Logger) *AuditHandler {
	return &AuditHandler{svc: svc, log: log}
}

// List handles GET /api/v1/audit
func (h *AuditHandler) List(w http.ResponseWriter, r *http.Request) {
	octx, ok := middleware.OrgFromContext(r.Context())
	if !ok {
		httputil.WriteError(w, http.StatusUnauthorized, "no org context")
		return
	}

	filter := parseAuditFilter(r)
	entries, total, err := h.svc.QueryAuditLog(r.Context(), octx.OrgID, filter)
	if err != nil {
		h.log.Error("audit log query", zap.Error(err))
		httputil.WriteError(w, http.StatusInternalServerError, "failed to query audit log")
		return
	}

	httputil.WriteJSON(w, http.StatusOK, map[string]any{
		"entries": entries,
		"total":   total,
		"page":    filter.Page,
		"per_page": filter.PerPage,
	})
}

// Export handles GET /api/v1/audit/export — streams a CSV of the audit log.
// Rate-limited to 5 requests per minute at the router level.
func (h *AuditHandler) Export(w http.ResponseWriter, r *http.Request) {
	octx, ok := middleware.OrgFromContext(r.Context())
	if !ok {
		httputil.WriteError(w, http.StatusUnauthorized, "no org context")
		return
	}

	filter := parseAuditFilter(r)
	filter.PerPage = 10000 // cap for export
	filter.Page = 1

	entries, _, err := h.svc.QueryAuditLog(r.Context(), octx.OrgID, filter)
	if err != nil {
		h.log.Error("audit log export", zap.Error(err))
		httputil.WriteError(w, http.StatusInternalServerError, "export failed")
		return
	}

	filename := fmt.Sprintf("vendorshield-audit-%s.csv", time.Now().UTC().Format("20060102"))
	w.Header().Set("Content-Type", "text/csv")
	w.Header().Set("Content-Disposition", "attachment; filename="+filename)

	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"timestamp", "actor_email", "actor_role", "action", "resource_type", "resource_id", "outcome", "status_code", "ip_address"})
	for _, e := range entries {
		_ = cw.Write([]string{
			e.Timestamp.UTC().Format(time.RFC3339),
			derefStr(e.ActorEmail),
			derefStr(e.ActorRole),
			e.Action,
			e.ResourceType,
			derefStr(e.ResourceID),
			e.Outcome,
			derefIntStr(e.StatusCode),
			derefStr(e.IPAddress),
		})
	}
	cw.Flush()
}

func parseAuditFilter(r *http.Request) AuditFilter {
	q := r.URL.Query()
	f := AuditFilter{
		Action:       q.Get("action"),
		ActorEmail:   q.Get("actor_email"),
		ResourceType: q.Get("resource_type"),
		Outcome:      q.Get("outcome"),
		Page:         1,
		PerPage:      50,
	}
	if from := q.Get("from"); from != "" {
		if t, err := time.Parse(time.RFC3339, from); err == nil {
			f.From = t
		}
	}
	if to := q.Get("to"); to != "" {
		if t, err := time.Parse(time.RFC3339, to); err == nil {
			f.To = t
		}
	}
	return f
}

func derefStr(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func derefIntStr(n *int) string {
	if n == nil {
		return ""
	}
	return fmt.Sprintf("%d", *n)
}
