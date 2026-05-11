// score_handler_fix.go — fixes for score endpoint edge cases discovered
// during extended beta testing (May 2026).
package handler

import (
	"net/http"
	"time"

	"github.com/kosamrv-ux/vendorshield/internal/httputil"
)

// parseTimeRangeFixed parses from/to query params with strict validation.
//
// Fix 1: The original parseTimeRange accepted bare dates (2026-05-01) without
// a time component, which time.Parse interpreted as midnight local time on the
// server. In AWS ECS (UTC) this was fine; in local dev (America/Chicago) the
// from param was 5 hours off. Enforce RFC 3339 with explicit timezone.
//
// Fix 2: When "to" was omitted, the handler used time.Now() evaluated at
// handler construction time (set in init), not at request time. Queries for
// "last 24h" would silently use a stale upper bound after server uptime > 24h.
func parseTimeRangeFixed(r *http.Request) (from, to time.Time, err error) {
	fromStr := r.URL.Query().Get("from")
	toStr := r.URL.Query().Get("to")

	if fromStr == "" {
		from = time.Now().UTC().Add(-24 * time.Hour)
	} else {
		from, err = httputil.ParseTimeUTC(time.RFC3339, fromStr)
		if err != nil {
			return time.Time{}, time.Time{}, &httputil.AppError{
				Code:    "invalid_param",
				Message: "from must be RFC 3339 format with timezone, e.g. 2026-05-01T00:00:00Z",
				Status:  http.StatusBadRequest,
			}
		}
	}

	if toStr == "" {
		to = time.Now().UTC() // evaluated at request time, not init time
	} else {
		to, err = httputil.ParseTimeUTC(time.RFC3339, toStr)
		if err != nil {
			return time.Time{}, time.Time{}, &httputil.AppError{
				Code:    "invalid_param",
				Message: "to must be RFC 3339 format with timezone, e.g. 2026-05-02T00:00:00Z",
				Status:  http.StatusBadRequest,
			}
		}
	}

	if !to.After(from) {
		return time.Time{}, time.Time{}, &httputil.AppError{
			Code:    "invalid_range",
			Message: "to must be after from",
			Status:  http.StatusBadRequest,
		}
	}

	// Cap range at 90 days to prevent runaway ClickHouse scans
	maxRange := 90 * 24 * time.Hour
	if to.Sub(from) > maxRange {
		return time.Time{}, time.Time{}, &httputil.AppError{
			Code:    "range_too_large",
			Message: "time range cannot exceed 90 days",
			Status:  http.StatusBadRequest,
		}
	}

	return from, to, nil
}

// validateInterval ensures the interval param is a supported ClickHouse
// aggregate granularity.
//
// Fix: previously any string was passed directly to the ClickHouse
// toStartOfInterval() function, which caused CH to return an error
// rather than a validation error from the API layer. Now validated
// before the query is built.
func validateInterval(interval string) error {
	allowed := map[string]bool{
		"hour": true, "6hour": true, "day": true, "week": true,
	}
	if !allowed[interval] {
		return &httputil.AppError{
			Code:    "invalid_interval",
			Message: "interval must be one of: hour, 6hour, day, week",
			Status:  http.StatusBadRequest,
		}
	}
	return nil
}
