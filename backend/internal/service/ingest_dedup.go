// Package service — ingest_dedup.go adds deduplication for ingest events.
//
// Production issue (2026-05-29): The NVD crawler was occasionally sending
// duplicate CVE records during retry runs after transient network errors.
// Each duplicate triggered a score recomputation, causing unnecessary load
// and spurious alert events for vendors whose score didn't actually change.
//
// Solution: Before inserting a CVE event into ClickHouse, check a short-lived
// Redis bloom filter (or exact set for the last 24h) to detect duplicates.
// The dedup key is sha256(cve_id + vendor_id + source) to prevent cross-vendor
// collisions.
package service

import (
	"context"
	"crypto/sha256"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	dedupTTL      = 24 * time.Hour
	dedupKeyPrefix = "ingest:dedup:"
)

// IngestDeduplicator tracks recently processed ingest events.
type IngestDeduplicator struct {
	redis *redis.Client
}

// NewIngestDeduplicator creates an IngestDeduplicator.
func NewIngestDeduplicator(rc *redis.Client) *IngestDeduplicator {
	return &IngestDeduplicator{redis: rc}
}

// IsDuplicate returns true if this event has already been processed within
// the dedup window (24h). It also marks the event as seen.
func (d *IngestDeduplicator) IsDuplicate(ctx context.Context, cveID, vendorID, source string) (bool, error) {
	key := dedupKeyPrefix + dedupHash(cveID, vendorID, source)

	// SetNX: set if not exists. Returns false (already exists = duplicate) or true (new).
	set, err := d.redis.SetNX(ctx, key, "1", dedupTTL).Result()
	if err != nil {
		// On Redis error, allow processing (fail open rather than dropping events)
		return false, fmt.Errorf("dedup check: %w", err)
	}
	return !set, nil // if SetNX returned false, the key existed → duplicate
}

// MarkProcessed explicitly marks an event as processed.
// Call after successful ingest to prevent reprocessing on retry.
func (d *IngestDeduplicator) MarkProcessed(ctx context.Context, cveID, vendorID, source string) error {
	key := dedupKeyPrefix + dedupHash(cveID, vendorID, source)
	return d.redis.Set(ctx, key, "1", dedupTTL).Err()
}

// dedupHash computes a deterministic dedup key.
func dedupHash(parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		h.Write([]byte(p))
		h.Write([]byte{0}) // separator
	}
	return fmt.Sprintf("%x", h.Sum(nil))[:16] // 16 hex chars = 64 bits
}
