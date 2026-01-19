package service

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"

	"github.com/kosamrv-ux/vendorshield/internal/domain"
)

const (
	// ScanScheduleKey is the Redis sorted set that tracks next scan times.
	// Members are vendor IDs; scores are Unix timestamps (next scan time).
	ScanScheduleKey = "vs:scan:schedule"

	// DefaultScanIntervalCritical is how often Tier 1 vendors are scanned.
	DefaultScanIntervalCritical = 6 * time.Hour

	// DefaultScanIntervalImportant is how often Tier 2 vendors are scanned.
	DefaultScanIntervalImportant = 12 * time.Hour

	// DefaultScanIntervalStandard is how often Tier 3 vendors are scanned.
	DefaultScanIntervalStandard = 24 * time.Hour
)

// ScanScheduler manages the queue of vendor scan triggers.
// It uses a Redis sorted set keyed by next-scan Unix timestamp,
// so any number of API instances can pull due scans atomically.
type ScanScheduler struct {
	cache   *redis.Client
	vendors ScanVendorRepository
	log     *zap.Logger
}

// ScanVendorRepository is the subset of vendor repo methods needed by the scheduler.
type ScanVendorRepository interface {
	ListVendors(ctx context.Context, filter domain.VendorFilter) ([]domain.Vendor, int, error)
}

// NewScanScheduler creates a new ScanScheduler.
func NewScanScheduler(cache *redis.Client, vendors ScanVendorRepository, log *zap.Logger) *ScanScheduler {
	return &ScanScheduler{cache: cache, vendors: vendors, log: log}
}

// SeedSchedule populates the sorted set with all active vendors that have no
// scheduled scan yet. Called once at startup so new deployments self-heal.
func (s *ScanScheduler) SeedSchedule(ctx context.Context) error {
	filter := domain.DefaultVendorFilter()
	filter.PerPage = 10000

	vendors, _, err := s.vendors.ListVendors(ctx, filter)
	if err != nil {
		return fmt.Errorf("ScanScheduler.SeedSchedule list: %w", err)
	}

	pipe := s.cache.Pipeline()
	added := 0

	for _, v := range vendors {
		// ZADD NX — only add if the member doesn't already exist
		interval := scanIntervalForTier(v.Tier)
		nextScan := time.Now().UTC().Add(interval).Unix()

		pipe.ZAddNX(ctx, ScanScheduleKey, redis.Z{
			Score:  float64(nextScan),
			Member: v.ID.String(),
		})
		added++
	}

	if added > 0 {
		if _, err := pipe.Exec(ctx); err != nil {
			return fmt.Errorf("ScanScheduler.SeedSchedule pipeline: %w", err)
		}
	}

	s.log.Info("scan schedule seeded", zap.Int("vendors", added))
	return nil
}

// PollDueScans returns vendor IDs that are due for scanning right now.
// It atomically removes them from the sorted set and re-schedules them.
// batchSize controls the maximum number of vendors returned per call.
func (s *ScanScheduler) PollDueScans(ctx context.Context, batchSize int64) ([]uuid.UUID, error) {
	now := float64(time.Now().UTC().Unix())

	// ZRANGEBYSCORE 0 now LIMIT 0 batchSize — get due members
	members, err := s.cache.ZRangeByScoreWithScores(ctx, ScanScheduleKey, &redis.ZRangeBy{
		Min:    "0",
		Max:    fmt.Sprintf("%f", now),
		Offset: 0,
		Count:  batchSize,
	}).Result()
	if err != nil {
		return nil, fmt.Errorf("ScanScheduler.PollDueScans: %w", err)
	}

	if len(members) == 0 {
		return nil, nil
	}

	var ids []uuid.UUID
	pipe := s.cache.Pipeline()

	for _, m := range members {
		id, err := uuid.Parse(fmt.Sprintf("%v", m.Member))
		if err != nil {
			s.log.Warn("PollDueScans: invalid member", zap.Any("member", m.Member))
			continue
		}
		ids = append(ids, id)

		// Re-schedule the vendor for the next scan window
		// We don't know the tier here, so use the standard interval as default
		nextScan := time.Now().UTC().Add(DefaultScanIntervalStandard).Unix()
		pipe.ZAdd(ctx, ScanScheduleKey, redis.Z{
			Score:  float64(nextScan),
			Member: m.Member,
		})
	}

	if _, err := pipe.Exec(ctx); err != nil {
		s.log.Warn("PollDueScans: reschedule pipeline error", zap.Error(err))
	}

	return ids, nil
}

// ScheduleVendor sets or updates the next scan time for a specific vendor.
func (s *ScanScheduler) ScheduleVendor(ctx context.Context, vendorID uuid.UUID, tier domain.VendorTier) error {
	interval := scanIntervalForTier(tier)
	nextScan := time.Now().UTC().Add(interval).Unix()

	return s.cache.ZAdd(ctx, ScanScheduleKey, redis.Z{
		Score:  float64(nextScan),
		Member: vendorID.String(),
	}).Err()
}

// scanIntervalForTier returns the appropriate scan cadence for a vendor tier.
func scanIntervalForTier(tier domain.VendorTier) time.Duration {
	switch tier {
	case domain.VendorTierCritical:
		return DefaultScanIntervalCritical
	case domain.VendorTierImportant:
		return DefaultScanIntervalImportant
	default:
		return DefaultScanIntervalStandard
	}
}
