// Package handler — pagination helpers for consistent cursor and page-based
// pagination across all list endpoints.
package handler

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"
)

const (
	// MaxPerPage is the hard ceiling on items returned per page.
	// Callers requesting more than this receive an error rather than a silent cap.
	MaxPerPage = 100

	// DefaultPerPage is used when the caller omits per_page.
	DefaultPerPage = 25

	// MaxTimeRange is the maximum span allowed for time-series endpoints.
	MaxTimeRange = 365 * 24 * time.Hour
)

// PageParams holds validated pagination parameters for offset-based endpoints.
type PageParams struct {
	Page    int
	PerPage int
	Offset  int
}

// ParsePageParams extracts and validates page/per_page from query string.
// Returns a 400-formatted error string on validation failure.
func ParsePageParams(r *http.Request) (PageParams, error) {
	page := 1
	perPage := DefaultPerPage

	if s := r.URL.Query().Get("page"); s != "" {
		v, err := strconv.Atoi(s)
		if err != nil || v < 1 {
			return PageParams{}, errors.New("page must be a positive integer")
		}
		page = v
	}

	if s := r.URL.Query().Get("per_page"); s != "" {
		v, err := strconv.Atoi(s)
		if err != nil || v < 1 {
			return PageParams{}, fmt.Errorf("per_page must be between 1 and %d", MaxPerPage)
		}
		if v > MaxPerPage {
			return PageParams{}, fmt.Errorf("per_page cannot exceed %d", MaxPerPage)
		}
		perPage = v
	}

	return PageParams{
		Page:    page,
		PerPage: perPage,
		Offset:  (page - 1) * perPage,
	}, nil
}

// CursorPayload is what we encode into an opaque pagination cursor token.
// Using a cursor (vs. offset) prevents the "page drift" problem where rows
// inserted between requests shift items between pages.
type CursorPayload struct {
	// LastID is the UUID of the last item on the previous page.
	LastID string `json:"id"`
	// LastValue is the sort column value of LastID (for keyset pagination).
	LastValue string `json:"v"`
	// Direction is "next" or "prev".
	Direction string `json:"d"`
}

// EncodeCursor encodes a CursorPayload as a URL-safe base64 string.
func EncodeCursor(p CursorPayload) (string, error) {
	data, err := json.Marshal(p)
	if err != nil {
		return "", fmt.Errorf("EncodeCursor: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(data), nil
}

// DecodeCursor decodes an opaque cursor string back to a CursorPayload.
func DecodeCursor(token string) (CursorPayload, error) {
	data, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return CursorPayload{}, fmt.Errorf("invalid cursor: %w", err)
	}
	var p CursorPayload
	if err := json.Unmarshal(data, &p); err != nil {
		return CursorPayload{}, fmt.Errorf("invalid cursor payload: %w", err)
	}
	return p, nil
}

// PaginatedMeta carries pagination metadata in API responses.
type PaginatedMeta struct {
	Page       int    `json:"page"`
	PerPage    int    `json:"per_page"`
	Total      int    `json:"total"`
	TotalPages int    `json:"total_pages"`
	NextCursor string `json:"next_cursor,omitempty"`
	PrevCursor string `json:"prev_cursor,omitempty"`
}

// CalcMeta computes derived pagination fields from a query result.
func CalcMeta(page, perPage, total int) PaginatedMeta {
	totalPages := 0
	if perPage > 0 {
		totalPages = (total + perPage - 1) / perPage
	}
	return PaginatedMeta{
		Page:       page,
		PerPage:    perPage,
		Total:      total,
		TotalPages: totalPages,
	}
}

// ListResponse is the standard envelope for paginated list endpoints.
type ListResponse[T any] struct {
	Data []T           `json:"data"`
	Meta PaginatedMeta `json:"meta"`
}

// TimeRangeParams holds validated time-range parameters for history endpoints.
type TimeRangeParams struct {
	From     time.Time
	To       time.Time
	Interval string
}

// ParseTimeRange parses and validates from/to/interval query params.
// Defaults: last 30 days at 1 h interval.
func ParseTimeRange(r *http.Request, allowedIntervals []string) (TimeRangeParams, error) {
	to := time.Now().UTC()
	from := to.Add(-30 * 24 * time.Hour)
	interval := "1h"

	if s := r.URL.Query().Get("from"); s != "" {
		t, err := time.Parse(time.RFC3339, s)
		if err != nil {
			return TimeRangeParams{}, errors.New("from must be RFC3339 format (e.g. 2026-01-15T00:00:00Z)")
		}
		from = t.UTC()
	}

	if s := r.URL.Query().Get("to"); s != "" {
		t, err := time.Parse(time.RFC3339, s)
		if err != nil {
			return TimeRangeParams{}, errors.New("to must be RFC3339 format (e.g. 2026-01-16T00:00:00Z)")
		}
		to = t.UTC()
	}

	if from.After(to) {
		return TimeRangeParams{}, errors.New("from must be before to")
	}

	if to.Sub(from) > MaxTimeRange {
		return TimeRangeParams{}, errors.New("time range cannot exceed 365 days")
	}

	if s := r.URL.Query().Get("interval"); s != "" {
		valid := false
		for _, allowed := range allowedIntervals {
			if s == allowed {
				valid = true
				break
			}
		}
		if !valid {
			return TimeRangeParams{}, fmt.Errorf("interval must be one of: %v", allowedIntervals)
		}
		interval = s
	}

	return TimeRangeParams{From: from, To: to, Interval: interval}, nil
}
