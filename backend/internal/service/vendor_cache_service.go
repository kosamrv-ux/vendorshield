package service

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/kosamrv-ux/vendorshield/internal/domain"
	"github.com/kosamrv-ux/vendorshield/internal/repository"
)

// CacheStore is the interface VendorCacheService uses for read-through caching.
type CacheStore interface {
	Get(ctx context.Context, key string, dst interface{}) (bool, error)
	Set(ctx context.Context, key string, v interface{}, ttl time.Duration)
	Invalidate(ctx context.Context, keys ...string)
	InvalidatePrefix(ctx context.Context, prefix string)
}

// VendorCacheService wraps VendorService with a Redis read-through cache.
// It is transparent to callers — all method signatures are identical to VendorService.
type VendorCacheService struct {
	inner VendorServiceInterface
	cache CacheStore
	log   *zap.Logger
}

// VendorServiceInterface defines what VendorCacheService delegates to.
type VendorServiceInterface interface {
	List(ctx context.Context, f domain.VendorFilter) ([]domain.VendorWithScore, int, error)
	GetByID(ctx context.Context, id uuid.UUID) (*domain.VendorWithScore, error)
	Create(ctx context.Context, in domain.CreateVendorInput) (*domain.Vendor, error)
	Update(ctx context.Context, id uuid.UUID, in domain.UpdateVendorInput) (*domain.Vendor, error)
	Delete(ctx context.Context, id uuid.UUID) error
}

// NewVendorCacheService wraps a VendorService with Redis caching.
func NewVendorCacheService(inner VendorServiceInterface, cache CacheStore, log *zap.Logger) *VendorCacheService {
	return &VendorCacheService{inner: inner, cache: cache, log: log}
}

// vendorListResult is the cacheable shape for List responses.
type vendorListResult struct {
	Vendors []domain.VendorWithScore `json:"vendors"`
	Total   int                      `json:"total"`
}

// List returns a paginated vendor list, serving from cache when available.
// Cache key encodes all filter fields; invalidated on any write to the vendors table.
func (s *VendorCacheService) List(ctx context.Context, f domain.VendorFilter) ([]domain.VendorWithScore, int, error) {
	tier := (*int)(nil)
	if f.Tier != nil {
		t := int(*f.Tier)
		tier = &t
	}
	key := repository.VendorListKey(f.Page, f.PerPage, tier, f.IsActive, f.Search)

	var cached vendorListResult
	hit, err := s.cache.Get(ctx, key, &cached)
	if err != nil {
		s.log.Warn("vendor list cache get error", zap.Error(err))
	}
	if hit {
		s.log.Debug("vendor list cache hit", zap.String("key", key))
		return cached.Vendors, cached.Total, nil
	}

	vendors, total, err := s.inner.List(ctx, f)
	if err != nil {
		return nil, 0, err
	}

	s.cache.Set(ctx, key, vendorListResult{Vendors: vendors, Total: total}, repository.TTLVendorList)
	return vendors, total, nil
}

// GetByID returns a single vendor from cache or database.
func (s *VendorCacheService) GetByID(ctx context.Context, id uuid.UUID) (*domain.VendorWithScore, error) {
	key := repository.VendorByIDKey(id.String())

	var cached domain.VendorWithScore
	hit, err := s.cache.Get(ctx, key, &cached)
	if err != nil {
		s.log.Warn("vendor by-id cache get error", zap.Error(err))
	}
	if hit {
		return &cached, nil
	}

	vendor, err := s.inner.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}

	s.cache.Set(ctx, key, vendor, repository.TTLVendorByID)
	return vendor, nil
}

// Create delegates to the inner service and invalidates the vendor list cache.
func (s *VendorCacheService) Create(ctx context.Context, in domain.CreateVendorInput) (*domain.Vendor, error) {
	v, err := s.inner.Create(ctx, in)
	if err != nil {
		return nil, err
	}
	s.cache.InvalidatePrefix(ctx, repository.CacheKeyVendorList)
	s.log.Debug("vendor list cache invalidated after create",
		zap.String("vendor_id", v.ID.String()))
	return v, nil
}

// Update delegates to the inner service and invalidates both the list and by-ID caches.
func (s *VendorCacheService) Update(ctx context.Context, id uuid.UUID, in domain.UpdateVendorInput) (*domain.Vendor, error) {
	v, err := s.inner.Update(ctx, id, in)
	if err != nil {
		return nil, err
	}
	s.cache.InvalidatePrefix(ctx, repository.CacheKeyVendorList)
	s.cache.Invalidate(ctx, repository.VendorByIDKey(id.String()))
	s.log.Debug("vendor caches invalidated after update", zap.String("vendor_id", id.String()))
	return v, nil
}

// Delete delegates to the inner service and invalidates caches.
func (s *VendorCacheService) Delete(ctx context.Context, id uuid.UUID) error {
	if err := s.inner.Delete(ctx, id); err != nil {
		return err
	}
	s.cache.InvalidatePrefix(ctx, repository.CacheKeyVendorList)
	s.cache.Invalidate(ctx, repository.VendorByIDKey(id.String()))
	return nil
}

// PortfolioStatsResult is the cached shape for portfolio-wide aggregates.
type PortfolioStatsResult struct {
	TotalVendors    int              `json:"total_vendors"`
	ActiveVendors   int              `json:"active_vendors"`
	CriticalAlerts  int              `json:"critical_alerts"`
	HighRiskCount   int              `json:"high_risk_count"`
	AvgScore        float64          `json:"avg_score"`
	ScoreByTier     map[string]float64 `json:"score_by_tier"`
	ComputedAt      time.Time        `json:"computed_at"`
}

// PortfolioCacheKey is the Redis key for portfolio stats.
const PortfolioCacheKey = repository.CacheKeyPortfolioStats

// SetPortfolioStats writes portfolio stats to cache.
func SetPortfolioStats(ctx context.Context, cache CacheStore, stats PortfolioStatsResult, log *zap.Logger) {
	cache.Set(ctx, PortfolioCacheKey, stats, repository.TTLPortfolioStats)
	log.Debug("portfolio stats cache updated",
		zap.String("key", PortfolioCacheKey),
		zap.Time("computed_at", stats.ComputedAt),
		zap.String("ttl", fmt.Sprintf("%v", repository.TTLPortfolioStats)),
	)
}

// GetPortfolioStats reads portfolio stats from cache.
// Returns (nil, nil) on a cache miss — caller must compute and call SetPortfolioStats.
func GetPortfolioStats(ctx context.Context, cache CacheStore, log *zap.Logger) (*PortfolioStatsResult, error) {
	var stats PortfolioStatsResult
	hit, err := cache.Get(ctx, PortfolioCacheKey, &stats)
	if err != nil {
		log.Warn("portfolio stats cache get error", zap.Error(err))
		return nil, nil
	}
	if !hit {
		return nil, nil
	}
	return &stats, nil
}
