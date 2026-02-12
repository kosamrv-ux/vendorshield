// Package httputil provides shared HTTP response helpers used across all handlers.
// Centralizing these eliminates the duplicated writeJSON/writeError functions
// that were previously copy-pasted into each handler package.
package httputil

import (
	"encoding/json"
	"net/http"
)

// ErrorResponse is the canonical error envelope returned by all API endpoints.
type ErrorResponse struct {
	Error ErrorBody `json:"error"`
}

// ErrorBody contains the machine-readable error code and human-readable message.
type ErrorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// WriteJSON serializes v as JSON and writes it with the given status code.
// Sets Content-Type to application/json.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		// At this point headers are already sent; best we can do is log.
		// Callers should use a middleware that handles this.
		_ = err
	}
}

// WriteError serializes an ErrorResponse with the given status code.
func WriteError(w http.ResponseWriter, status int, code, message string) {
	WriteJSON(w, status, ErrorResponse{
		Error: ErrorBody{Code: code, Message: message},
	})
}

// WriteNoContent sends a 204 No Content response.
func WriteNoContent(w http.ResponseWriter) {
	w.WriteHeader(http.StatusNoContent)
}

// WriteCreated serializes v as JSON with status 201 Created.
func WriteCreated(w http.ResponseWriter, v any) {
	WriteJSON(w, http.StatusCreated, v)
}

// PaginatedResponse wraps a list response with pagination metadata.
type PaginatedResponse struct {
	Data       any   `json:"data"`
	Total      int   `json:"total"`
	Page       int   `json:"page"`
	PerPage    int   `json:"per_page"`
	TotalPages int   `json:"total_pages"`
}

// WritePaginated sends a paginated JSON response.
func WritePaginated(w http.ResponseWriter, data any, total, page, perPage int) {
	totalPages := total / perPage
	if total%perPage != 0 {
		totalPages++
	}

	WriteJSON(w, http.StatusOK, PaginatedResponse{
		Data:       data,
		Total:      total,
		Page:       page,
		PerPage:    perPage,
		TotalPages: totalPages,
	})
}
