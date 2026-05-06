// Package httputil — errors.go provides structured error types and helpers
// for consistent HTTP error responses across all handlers.
//
// Production learnings that drove this refactor:
//   - Empty vendor list returned 500 when ClickHouse returned nil slice vs []
//   - Timezone-aware timestamps were parsed as UTC in some handlers but local in others
//   - URL-encoded query params with non-ASCII characters caused silent panics
//     in the vendor search handler (missing utf8.Valid check)
//   - Rate limit errors returned 429 with no Retry-After header, causing clients
//     to hammer the API on exponential backoff collision
package httputil

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"
	"unicode/utf8"
)

// AppError is a structured application error with HTTP status and machine-readable code.
type AppError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Status  int    `json:"-"`
	Cause   error  `json:"-"`
}

func (e *AppError) Error() string {
	if e.Cause != nil {
		return fmt.Sprintf("%s: %v", e.Message, e.Cause)
	}
	return e.Message
}

func (e *AppError) Unwrap() error { return e.Cause }

// Sentinel error codes used across handlers.
var (
	ErrNotFound       = &AppError{Code: "not_found", Status: http.StatusNotFound, Message: "resource not found"}
	ErrUnauthorized   = &AppError{Code: "unauthorized", Status: http.StatusUnauthorized, Message: "authentication required"}
	ErrForbidden      = &AppError{Code: "forbidden", Status: http.StatusForbidden, Message: "access denied"}
	ErrBadRequest     = &AppError{Code: "bad_request", Status: http.StatusBadRequest, Message: "invalid request"}
	ErrInternalServer = &AppError{Code: "internal_error", Status: http.StatusInternalServerError, Message: "internal server error"}
	ErrEmptyResult    = &AppError{Code: "empty_result", Status: http.StatusOK, Message: "no results found"}
)

// WriteError writes a JSON error response with the given status code.
func WriteError(w http.ResponseWriter, status int, message string) {
	WriteJSON(w, status, map[string]string{"error": message})
}

// WriteAppError writes a structured AppError response.
func WriteAppError(w http.ResponseWriter, err *AppError) {
	WriteJSON(w, err.Status, err)
}

// WriteJSON serializes v to JSON and writes it with the given status code.
// Always sets Content-Type: application/json.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		// At this point headers are already written — log only
		_ = err
	}
}

// WriteNotFound writes a 404 with a consistent not-found body.
func WriteNotFound(w http.ResponseWriter) {
	WriteError(w, http.StatusNotFound, "not found")
}

// WriteRateLimited writes a 429 with a Retry-After header.
// retryAfter is how many seconds the client should wait before retrying.
func WriteRateLimited(w http.ResponseWriter, retryAfter int) {
	w.Header().Set("Retry-After", fmt.Sprintf("%d", retryAfter))
	WriteError(w, http.StatusTooManyRequests, fmt.Sprintf("rate limit exceeded; retry after %ds", retryAfter))
}

// WriteEmptyList writes a consistent empty-list response (200 with empty array)
// rather than nil/null, preventing frontend JSON parse errors on empty result sets.
// Production bug: ClickHouse driver returned nil slice for zero-row results;
// encoding nil slice produces JSON null instead of [].
func WriteEmptyList(w http.ResponseWriter, key string) {
	WriteJSON(w, http.StatusOK, map[string]any{
		key:   []any{},
		"total": 0,
	})
}

// MapDBError translates common database errors to AppErrors.
func MapDBError(err error) *AppError {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return &AppError{
		Code:    "db_error",
		Status:  http.StatusInternalServerError,
		Message: "database error",
		Cause:   err,
	}
}

// ValidateUTF8 returns an error if s contains invalid UTF-8 sequences.
// Used to prevent silent panics in search query handling.
// Production bug: vendor search with curl -G --data-urlencode passing
// malformed multibyte sequences caused json.Marshal to emit invalid JSON.
func ValidateUTF8(s string) error {
	if !utf8.ValidString(s) {
		return fmt.Errorf("query contains invalid UTF-8 characters")
	}
	return nil
}

// ParseTimeUTC parses a timestamp string and always returns UTC.
// Production bug: time.Parse with a local timezone layout produced times
// in the server's local timezone (America/New_York in staging, UTC in prod),
// causing audit log entries to have inconsistent timestamps across environments.
func ParseTimeUTC(layout, value string) (time.Time, error) {
	t, err := time.Parse(layout, value)
	if err != nil {
		return time.Time{}, err
	}
	return t.UTC(), nil
}

// NormalizeSlice converts a nil slice to an empty slice.
// Prevents JSON encoding nil as null in list responses.
func NormalizeSlice[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}
