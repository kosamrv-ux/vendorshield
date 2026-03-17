// Package middleware — audit logging for sensitive operations.
// The audit log captures who did what to which resource, and when.
// It writes structured JSON to a dedicated zap logger that is configured
// to ship to CloudWatch Logs /vendorshield/<env>/audit (separate from
// the application log group) for compliance and incident investigation.
package middleware

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5/middleware"
	"github.com/google/uuid"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

// AuditEvent represents a single auditable action.
type AuditEvent struct {
	// EventID is a unique ID for this audit event (UUID v4).
	EventID string `json:"event_id"`

	// Timestamp is when the event was logged (UTC).
	Timestamp time.Time `json:"timestamp"`

	// Actor identifies who performed the action.
	Actor AuditActor `json:"actor"`

	// Action describes what was done.
	Action string `json:"action"`

	// Resource identifies what was acted upon.
	Resource AuditResource `json:"resource"`

	// Outcome is "success" or "failure".
	Outcome string `json:"outcome"`

	// StatusCode is the HTTP response status code.
	StatusCode int `json:"status_code,omitempty"`

	// RequestID correlates this event with application logs.
	RequestID string `json:"request_id,omitempty"`

	// IPAddress is the client IP (after proxy forwarding).
	IPAddress string `json:"ip_address,omitempty"`

	// UserAgent is the client user-agent string.
	UserAgent string `json:"user_agent,omitempty"`

	// Details contains action-specific structured metadata.
	Details map[string]interface{} `json:"details,omitempty"`
}

// AuditActor describes the entity performing an action.
type AuditActor struct {
	UserID string `json:"user_id,omitempty"`
	Email  string `json:"email,omitempty"`
	Role   string `json:"role,omitempty"`
	// Service is set when the action is performed by a service account (e.g., crawler).
	Service string `json:"service,omitempty"`
}

// AuditResource identifies the object being acted upon.
type AuditResource struct {
	Type string `json:"type"`
	ID   string `json:"id,omitempty"`
	Name string `json:"name,omitempty"`
}

// AuditActions are the operation codes logged to the audit trail.
// These map to HTTP methods + endpoints, not one-to-one but semantically.
const (
	AuditActionVendorCreate       = "vendor.create"
	AuditActionVendorUpdate       = "vendor.update"
	AuditActionVendorDelete       = "vendor.delete"
	AuditActionAlertAcknowledge   = "alert.acknowledge"
	AuditActionPolicyCreate       = "policy.create"
	AuditActionPolicyUpdate       = "policy.update"
	AuditActionPolicyDelete       = "policy.delete"
	AuditActionUserLogin          = "auth.login"
	AuditActionUserLogout         = "auth.logout"
	AuditActionTokenRefresh       = "auth.token_refresh"
	AuditActionUserCreate         = "user.create"
	AuditActionExportDownload     = "export.download"
	AuditActionIngestReceived     = "ingest.received"
	AuditActionScoreManualTrigger = "score.manual_trigger"
)

// AuditLogger wraps a zap.Logger and writes AuditEvents as structured JSON.
// Separate from the application logger so audit events go to a dedicated
// CloudWatch log group with a longer retention policy.
type AuditLogger struct {
	log *zap.Logger
}

// NewAuditLogger creates an AuditLogger backed by the given zap.Logger.
// In production, configure the underlying logger to write to the audit
// log group without sampling — every event must be recorded.
func NewAuditLogger(log *zap.Logger) *AuditLogger {
	return &AuditLogger{log: log}
}

// Log records an audit event. It never returns an error — if the write
// fails, it logs a warning to the application logger but does not block
// the operation. (Audit log unavailability should alert, not cause downtime.)
func (a *AuditLogger) Log(ctx context.Context, event AuditEvent) {
	if event.EventID == "" {
		event.EventID = uuid.New().String()
	}
	if event.Timestamp.IsZero() {
		event.Timestamp = time.Now().UTC()
	}

	a.log.Info("audit",
		zap.String("event_id", event.EventID),
		zap.Time("timestamp", event.Timestamp),
		zap.Object("actor", zapAuditActor(event.Actor)),
		zap.String("action", event.Action),
		zap.Object("resource", zapAuditResource(event.Resource)),
		zap.String("outcome", event.Outcome),
		zap.Int("status_code", event.StatusCode),
		zap.String("request_id", event.RequestID),
		zap.String("ip_address", event.IPAddress),
		zap.Any("details", event.Details),
	)
}

// AuditHTTP returns middleware that automatically logs mutating HTTP requests
// (POST, PUT, PATCH, DELETE) to the audit log. GET and HEAD are not logged —
// read operations are tracked by the application access log.
//
// For fine-grained control (e.g., logging specific fields from request body),
// use AuditLogger.Log directly in the handler.
func AuditHTTP(auditLog *AuditLogger) func(next http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			method := r.Method
			if method == http.MethodGet || method == http.MethodHead || method == http.MethodOptions {
				next.ServeHTTP(w, r)
				return
			}

			// Capture response status via a wrapped ResponseWriter.
			ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)

			// Record start time for latency tracking.
			start := time.Now()

			next.ServeHTTP(ww, r)

			status := ww.Status()
			outcome := "success"
			if status >= 400 {
				outcome = "failure"
			}

			actor := actorFromContext(r.Context())
			resource := resourceFromPath(r.URL.Path)
			action := httpMethodToAction(method, resource.Type)
			requestID := middleware.GetReqID(r.Context())

			auditLog.Log(r.Context(), AuditEvent{
				Actor:     actor,
				Action:    action,
				Resource:  resource,
				Outcome:   outcome,
				StatusCode: status,
				RequestID: requestID,
				IPAddress: clientIP(r),
				UserAgent: r.UserAgent(),
				Details: map[string]interface{}{
					"method":      method,
					"path":        r.URL.Path,
					"latency_ms":  time.Since(start).Milliseconds(),
				},
			})
		})
	}
}

// actorFromContext extracts user identity from the JWT claims stored in ctx.
func actorFromContext(ctx context.Context) AuditActor {
	userID, _ := UserIDFromContext(ctx)
	role, _ := UserRoleFromContext(ctx)

	actor := AuditActor{
		Role: role,
	}
	if userID != uuid.Nil {
		actor.UserID = userID.String()
	}
	return actor
}

// resourceFromPath extracts resource type and ID from a URL path.
// e.g. /api/v1/vendors/uuid-here → {Type: "vendor", ID: "uuid-here"}
func resourceFromPath(path string) AuditResource {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	// Expected: ["api", "v1", "<resource>", "<id?>", ...]
	if len(parts) < 3 {
		return AuditResource{Type: "unknown"}
	}

	res := AuditResource{Type: singular(parts[2])}
	if len(parts) > 3 {
		res.ID = parts[3]
	}
	return res
}

// singular converts a plural resource name to singular for the audit log.
func singular(s string) string {
	switch s {
	case "vendors":
		return "vendor"
	case "alerts":
		return "alert"
	case "policies":
		return "policy"
	case "users":
		return "user"
	case "exports":
		return "export"
	default:
		return s
	}
}

// httpMethodToAction maps an HTTP method + resource type to an audit action code.
func httpMethodToAction(method, resourceType string) string {
	switch method {
	case http.MethodPost:
		return resourceType + ".create"
	case http.MethodPut, http.MethodPatch:
		return resourceType + ".update"
	case http.MethodDelete:
		return resourceType + ".delete"
	default:
		return resourceType + "." + strings.ToLower(method)
	}
}

// clientIP extracts the real client IP respecting X-Forwarded-For from the ALB.
// The ALB always appends the real client IP last in the XFF header.
func clientIP(r *http.Request) string {
	xff := r.Header.Get("X-Forwarded-For")
	if xff != "" {
		parts := strings.Split(xff, ",")
		return strings.TrimSpace(parts[len(parts)-1])
	}
	// Fall back to RemoteAddr (last hop IP, usually the ALB itself in production).
	return r.RemoteAddr
}

// bodyPreview reads up to n bytes from the request body for audit logging,
// then replaces the body with a new reader so the handler can still read it.
// Sensitive fields (passwords, tokens) must be redacted by the caller.
func bodyPreview(r *http.Request, n int) ([]byte, *http.Request) {
	if r.Body == nil || r.ContentLength == 0 {
		return nil, r
	}

	preview := make([]byte, n)
	count, _ := io.ReadFull(r.Body, preview)
	preview = preview[:count]

	// Restore body for downstream handlers.
	remaining, _ := io.ReadAll(r.Body)
	_ = r.Body.Close()
	r.Body = io.NopCloser(io.MultiReader(
		bytes.NewReader(preview),
		bytes.NewReader(remaining),
	))

	// Compact JSON for log readability.
	var buf bytes.Buffer
	if json.Compact(&buf, preview) == nil {
		return buf.Bytes(), r
	}
	return preview, r
}

// ── zap object marshalers ─────────────────────────────────────────────────────

type zapAuditActor AuditActor

func (a zapAuditActor) MarshalLogObject(enc zapcore.ObjectEncoder) error {
	enc.AddString("user_id", a.UserID)
	enc.AddString("email", a.Email)
	enc.AddString("role", a.Role)
	enc.AddString("service", a.Service)
	return nil
}

type zapAuditResource AuditResource

func (r zapAuditResource) MarshalLogObject(enc zapcore.ObjectEncoder) error {
	enc.AddString("type", r.Type)
	enc.AddString("id", r.ID)
	enc.AddString("name", r.Name)
	return nil
}
