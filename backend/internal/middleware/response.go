package middleware

import (
	"encoding/json"
	"net/http"

	"github.com/google/uuid"
)

// APIError is the standard error response body.
type APIError struct {
	Error APIErrorDetail `json:"error"`
}

// APIErrorDetail contains the error code, message, and request ID.
type APIErrorDetail struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	RequestID string `json:"request_id,omitempty"`
}

// PaginatedResponse wraps a list result with pagination metadata.
type PaginatedResponse[T any] struct {
	Data       []T        `json:"data"`
	Pagination Pagination `json:"pagination"`
}

// Pagination contains metadata for paginated list responses.
type Pagination struct {
	Page       int `json:"page"`
	PerPage    int `json:"per_page"`
	Total      int `json:"total"`
	TotalPages int `json:"total_pages"`
}

// writeJSON serializes v as JSON and writes it with the given status code.
func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// writeError writes a standard API error response.
func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, APIError{
		Error: APIErrorDetail{
			Code:    code,
			Message: message,
		},
	})
}

// writeErrorWithRequestID writes an error response that includes the request ID.
func writeErrorWithRequestID(w http.ResponseWriter, status int, code, message, requestID string) {
	writeJSON(w, status, APIError{
		Error: APIErrorDetail{
			Code:      code,
			Message:   message,
			RequestID: requestID,
		},
	})
}

// newRequestID generates a short request ID for error correlation.
func newRequestID() string {
	id := uuid.New()
	return "req_" + id.String()[:8]
}
