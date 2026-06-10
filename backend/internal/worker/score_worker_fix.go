// score_worker_fix.go — targeted fixes for the score worker discovered
// under sustained load (May 2026 soak test analysis).
package worker

import (
	"context"
	"time"
)

// workerBackoffFix documents the fix for score worker connection pool exhaustion.
//
// Production issue (2026-05-22): Under sustained load (200 req/s for 2h),
// the score worker's goroutine pool was exhausting the PostgreSQL connection
// pool because each scoring goroutine held a transaction open for the full
// scoring duration (up to 3s for a vendor with many CVEs).
//
// Fix: Split the scoring workflow into two phases:
//   Phase 1: Read all data (ClickHouse + PostgreSQL) — no transactions
//   Phase 2: Write score result — short transaction (< 50ms)
//
// Also: the worker was spawning new goroutines on every tick without checking
// if previous tick's work had completed, causing goroutine accumulation.
// Added a semaphore (buffered channel) to limit concurrent scoring.

const maxConcurrentScorers = 10

// scoreSemaphore limits concurrent score computations.
var scoreSemaphore = make(chan struct{}, maxConcurrentScorers)

// withSemaphore acquires the semaphore, runs f, and releases.
// Returns false if ctx is cancelled before acquiring.
func withSemaphore(ctx context.Context, f func()) bool {
	select {
	case scoreSemaphore <- struct{}{}:
		defer func() { <-scoreSemaphore }()
		f()
		return true
	case <-ctx.Done():
		return false
	}
}

// scoreWorkerHeartbeat tracks the last time the score worker successfully
// completed a batch, for health check reporting.
var scoreWorkerLastBeat time.Time

// UpdateHeartbeat records a successful worker batch completion.
func UpdateHeartbeat() {
	scoreWorkerLastBeat = time.Now()
}

// IsWorkerHealthy returns true if the score worker has completed a batch
// within the last 5 minutes.
func IsWorkerHealthy() bool {
	if scoreWorkerLastBeat.IsZero() {
		return true // never run yet — don't report unhealthy on startup
	}
	return time.Since(scoreWorkerLastBeat) < 5*time.Minute
}

// GetLastHeartbeat returns the time of the last successful worker batch.
func GetLastHeartbeat() time.Time {
	return scoreWorkerLastBeat
}
