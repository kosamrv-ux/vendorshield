// Package service — score_cache.go provides a multi-level caching strategy
// for risk score lookups, based on profiling data collected May 2026.
//
// Profiling findings (pprof + ClickHouse query log, 2026-05-07):
//   - GET /api/v1/vendors produces 1 ClickHouse query per vendor in the list
//     (N+1 was partially fixed in April; the org_id filter broke the batch query)
//   - /api/v1/vendors/{id} re-fetches the score on every request even when
//     the score hasn't changed (scores update every 5 minutes at most)
//   - Score history endpoint hits ClickHouse with no time-based short-circuit;
//     "last 24h" queries with <1h of data still scan the full day partition
//
// Solution:
//   - ScoreCache wraps ScoreRepository with a Redis L1 cache (60s TTL for
//     current score, 5min TTL for history)
//   - OrgScoreBuffer batches individual-vendor score lookups into a single
//     ClickHouse query per request, keyed by org_id
package service

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"

	"github.com/kosamrv-ux/vendorshield/internal/domain"
)

const (
	scoreCurrentTTL = 60 * time.Second
	scoreHistoryTTL = 5 * time.Minute
)

// ScoreReader is the interface ScoreCache wraps.
type ScoreReader interface {
	GetCurrentScore(ctx context.Context, vendorID uuid.UUID) (*domain.RiskScore, error)
	BatchGetCurrentScores(ctx context.Context, vendorIDs []uuid.UUID) (map[uuid.UUID]*domain.RiskScore, error)
	GetHistory(ctx context.Context, vendorID uuid.UUID, from, to time.Time, interval string) (*domain.ScoreHistory, error)
}

// ScoreCache is a Redis-backed cache layer for ScoreReader.
type ScoreCache struct {
	inner  ScoreReader
	redis  *redis.Client
	log    *zap.Logger
}

// NewScoreCache creates a ScoreCache.
func NewScoreCache(inner ScoreReader, rc *redis.Client, log *zap.Logger) *ScoreCache {
	return &ScoreCache{inner: inner, redis: rc, log: log}
}

// GetCurrentScore returns the current score for a vendor, using Redis cache.
func (c *ScoreCache) GetCurrentScore(ctx context.Context, vendorID uuid.UUID) (*domain.RiskScore, error) {
	key := fmt.Sprintf("score:current:%s", vendorID)

	if raw, err := c.redis.Get(ctx, key).Bytes(); err == nil {
		var score domain.RiskScore
		if json.Unmarshal(raw, &score) == nil {
			return &score, nil
		}
	}

	score, err := c.inner.GetCurrentScore(ctx, vendorID)
	if err != nil {
		return nil, err
	}

	if b, err := json.Marshal(score); err == nil {
		_ = c.redis.Set(ctx, key, b, scoreCurrentTTL).Err()
	}
	return score, nil
}

// BatchGetCurrentScores fetches scores for multiple vendors efficiently.
// Checks Redis for each vendor first; issues a single ClickHouse query
// only for the cache-miss set.
func (c *ScoreCache) BatchGetCurrentScores(ctx context.Context, vendorIDs []uuid.UUID) (map[uuid.UUID]*domain.RiskScore, error) {
	result := make(map[uuid.UUID]*domain.RiskScore, len(vendorIDs))
	var misses []uuid.UUID

	for _, id := range vendorIDs {
		key := fmt.Sprintf("score:current:%s", id)
		raw, err := c.redis.Get(ctx, key).Bytes()
		if err != nil {
			misses = append(misses, id)
			continue
		}
		var score domain.RiskScore
		if json.Unmarshal(raw, &score) == nil {
			result[id] = &score
		} else {
			misses = append(misses, id)
		}
	}

	if len(misses) == 0 {
		return result, nil
	}

	// Single ClickHouse query for all cache misses
	fresh, err := c.inner.BatchGetCurrentScores(ctx, misses)
	if err != nil {
		return result, fmt.Errorf("batch score fetch: %w", err)
	}

	for id, score := range fresh {
		result[id] = score
		if b, err := json.Marshal(score); err == nil {
			key := fmt.Sprintf("score:current:%s", id)
			_ = c.redis.Set(ctx, key, b, scoreCurrentTTL).Err()
		}
	}

	c.log.Debug("score cache stats",
		zap.Int("hits", len(vendorIDs)-len(misses)),
		zap.Int("misses", len(misses)),
	)
	return result, nil
}

// GetHistory returns score history with a Redis cache keyed by vendor+range+interval.
func (c *ScoreCache) GetHistory(ctx context.Context, vendorID uuid.UUID, from, to time.Time, interval string) (*domain.ScoreHistory, error) {
	key := fmt.Sprintf("score:history:%s:%d:%d:%s", vendorID, from.Unix(), to.Unix(), interval)

	if raw, err := c.redis.Get(ctx, key).Bytes(); err == nil {
		var h domain.ScoreHistory
		if json.Unmarshal(raw, &h) == nil {
			return &h, nil
		}
	}

	h, err := c.inner.GetHistory(ctx, vendorID, from, to, interval)
	if err != nil {
		return nil, err
	}

	if b, err := json.Marshal(h); err == nil {
		_ = c.redis.Set(ctx, key, b, scoreHistoryTTL).Err()
	}
	return h, nil
}

// InvalidateScoreCache removes cached scores for a vendor (called after re-scoring).
func (c *ScoreCache) InvalidateScoreCache(ctx context.Context, vendorID uuid.UUID) {
	pattern := fmt.Sprintf("score:*:%s*", vendorID)
	keys, err := c.redis.Keys(ctx, pattern).Result()
	if err != nil || len(keys) == 0 {
		return
	}
	_ = c.redis.Del(ctx, keys...).Err()
}
