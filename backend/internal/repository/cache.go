// Package repository provides a generic Redis cache wrapper used across
// VendorShield repositories to cache expensive ClickHouse queries.
package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"
)

// CacheKeyPrefix constants used across VendorShield.
// All keys follow the pattern: vs:<namespace>:<qualifier>
// This ensures easy flushing of sub-namespaces with SCAN + pattern matching.
const (
	// CacheKeyVendorList is the prefix for paginated vendor list results.
	// Full key: vs:cache:vendors:list:<hash(filter)>
	CacheKeyVendorList = "vs:cache:vendors:list"

	// CacheKeyVendorByID is the prefix for single vendor lookups.
	// Full key: vs:cache:vendor:id:<uuid>
	CacheKeyVendorByID = "vs:cache:vendor:id"

	// CacheKeyVendorScore is the prefix for current risk scores.
	// Full key: vs:cache:score:<vendor_uuid>
	// Note: also managed by ScoreService — this const is shared.
	CacheKeyVendorScore = "vs:score"

	// CacheKeyAlertPolicy caches alert policy rows (rarely change).
	// Full key: vs:cache:policy:<vendor_uuid>
	CacheKeyAlertPolicy = "vs:cache:policy"

	// CacheKeyPortfolioStats is the org-wide aggregate cached separately.
	// Full key: vs:cache:portfolio:stats
	CacheKeyPortfolioStats = "vs:cache:portfolio:stats"
)

// Default TTLs tuned to observed query latencies in staging.
// Vendor list (P99 ≈ 85 ms with index scans) — cache 30 s for hot dashboards.
// Single vendor (P99 ≈ 12 ms) — cache 60 s.
// Portfolio stats (P99 ≈ 220 ms across all vendors) — cache 2 min.
const (
	TTLVendorList      = 30 * time.Second
	TTLVendorByID      = 60 * time.Second
	TTLPortfolioStats  = 2 * time.Minute
	TTLAlertPolicy     = 5 * time.Minute
)

// RedisCache wraps go-redis and provides typed get/set helpers.
// It is safe for concurrent use.
type RedisCache struct {
	client *redis.Client
	log    *zap.Logger
}

// NewRedisCache creates a new RedisCache.
func NewRedisCache(client *redis.Client, log *zap.Logger) *RedisCache {
	return &RedisCache{client: client, log: log}
}

// Get retrieves a cached value and unmarshals it into dst.
// Returns (false, nil) on a cache miss; (false, err) on a Redis or unmarshal error.
func (c *RedisCache) Get(ctx context.Context, key string, dst interface{}) (hit bool, err error) {
	data, err := c.client.Get(ctx, key).Bytes()
	if errors.Is(err, redis.Nil) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("cache Get %q: %w", key, err)
	}

	if err := json.Unmarshal(data, dst); err != nil {
		// Corrupted cache entry — delete and treat as miss.
		c.log.Warn("cache entry unmarshal failed, evicting",
			zap.String("key", key), zap.Error(err))
		_ = c.client.Del(ctx, key).Err()
		return false, nil
	}

	return true, nil
}

// Set marshals v and stores it under key with the given TTL.
// Errors are logged but not returned — cache failures must never break reads.
func (c *RedisCache) Set(ctx context.Context, key string, v interface{}, ttl time.Duration) {
	data, err := json.Marshal(v)
	if err != nil {
		c.log.Warn("cache Set marshal failed", zap.String("key", key), zap.Error(err))
		return
	}

	if err := c.client.Set(ctx, key, data, ttl).Err(); err != nil {
		c.log.Warn("cache Set failed", zap.String("key", key), zap.Error(err))
	}
}

// Invalidate deletes one or more cache keys.
func (c *RedisCache) Invalidate(ctx context.Context, keys ...string) {
	if len(keys) == 0 {
		return
	}
	if err := c.client.Del(ctx, keys...).Err(); err != nil {
		c.log.Warn("cache Invalidate failed",
			zap.Strings("keys", keys), zap.Error(err))
	}
}

// InvalidatePrefix deletes all keys matching vs:cache:<prefix>:*
// Uses SCAN to avoid blocking Redis — safe on large keyspaces.
func (c *RedisCache) InvalidatePrefix(ctx context.Context, prefix string) {
	pattern := prefix + ":*"
	var cursor uint64

	for {
		keys, next, err := c.client.Scan(ctx, cursor, pattern, 100).Result()
		if err != nil {
			c.log.Warn("cache InvalidatePrefix scan failed",
				zap.String("pattern", pattern), zap.Error(err))
			return
		}
		if len(keys) > 0 {
			if err := c.client.Del(ctx, keys...).Err(); err != nil {
				c.log.Warn("cache InvalidatePrefix del failed",
					zap.Strings("keys", keys), zap.Error(err))
			}
		}
		cursor = next
		if cursor == 0 {
			break
		}
	}
}

// VendorListKey builds the cache key for a vendor list filter.
// We hash the filter fields that affect query results to keep the key short.
func VendorListKey(page, perPage int, tier *int, isActive *bool, search string) string {
	tierStr := "nil"
	if tier != nil {
		tierStr = fmt.Sprintf("%d", *tier)
	}
	activeStr := "nil"
	if isActive != nil {
		if *isActive {
			activeStr = "t"
		} else {
			activeStr = "f"
		}
	}
	return fmt.Sprintf("%s:%d:%d:%s:%s:%s",
		CacheKeyVendorList, page, perPage, tierStr, activeStr, search)
}

// VendorByIDKey builds the cache key for a single vendor lookup.
func VendorByIDKey(id string) string {
	return fmt.Sprintf("%s:%s", CacheKeyVendorByID, id)
}
