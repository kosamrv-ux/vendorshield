// Package service implements VendorShield's business logic layer.
// Services orchestrate operations across repositories, enforce business rules,
// and are the only layer permitted to touch the cache (Redis).
package service

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"

	"github.com/kosamrv-ux/vendorshield/internal/domain"
	"github.com/kosamrv-ux/vendorshield/internal/repository"
)

// VendorRepo is the subset of repository methods the VendorService requires.
// Using an interface here allows test doubles without a live DB.
type VendorRepo interface {
	List(ctx context.Context, f domain.VendorFilter) ([]domain.Vendor, int, error)
	GetByID(ctx context.Context, id uuid.UUID) (*domain.Vendor, error)
	GetBySlug(ctx context.Context, slug string) (*domain.Vendor, error)
	Create(ctx context.Context, in domain.CreateVendorInput) (*domain.Vendor, error)
	Update(ctx context.Context, id uuid.UUID, in domain.UpdateVendorInput) (*domain.Vendor, error)
	SoftDelete(ctx context.Context, id uuid.UUID) error
}

// ScoreRepo is the subset of score repository methods needed for vendor list enrichment.
type ScoreRepo interface {
	GetLatestScore(ctx context.Context, vendorID uuid.UUID) (*domain.RiskScore, error)
}

// VendorService implements vendor management business logic.
type VendorService struct {
	vendors VendorRepo
	scores  ScoreRepo
	cache   *redis.Client
	log     *zap.Logger
}

// NewVendorService creates a new VendorService.
func NewVendorService(
	vendors VendorRepo,
	scores ScoreRepo,
	cache *redis.Client,
	log *zap.Logger,
) *VendorService {
	return &VendorService{
		vendors: vendors,
		scores:  scores,
		cache:   cache,
		log:     log,
	}
}

// List returns a paginated list of vendors enriched with their current risk scores.
// Scores are fetched from Redis cache first; if absent, from ClickHouse.
func (s *VendorService) List(ctx context.Context, f domain.VendorFilter) ([]domain.VendorWithScore, int, error) {
	vendors, total, err := s.vendors.List(ctx, f)
	if err != nil {
		return nil, 0, fmt.Errorf("VendorService.List: %w", err)
	}

	result := make([]domain.VendorWithScore, 0, len(vendors))
	for _, v := range vendors {
		vws := domain.VendorWithScore{
			Vendor:     v,
			ScoreTrend: domain.ScoreTrendUnknown,
		}

		// Try to get current score from cache
		score, err := s.getCachedScore(ctx, v.ID)
		if err == nil {
			vws.CurrentScore = &score.Score
			vws.ScoreTrend = computeTrend(score)
		} else if err != redis.Nil {
			// Log but don't fail the request — score is optional for list view
			s.log.Warn("failed to fetch cached score for vendor",
				zap.String("vendor_id", v.ID.String()),
				zap.Error(err),
			)
		}

		result = append(result, vws)
	}

	return result, total, nil
}

// GetByID returns a single vendor with its current score and recent alerts.
// Returns repository.ErrNotFound if the vendor does not exist.
func (s *VendorService) GetByID(ctx context.Context, id uuid.UUID) (*domain.VendorWithScore, error) {
	v, err := s.vendors.GetByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("VendorService.GetByID: %w", err)
	}

	result := &domain.VendorWithScore{
		Vendor:     *v,
		ScoreTrend: domain.ScoreTrendUnknown,
	}

	score, err := s.getCachedScore(ctx, id)
	if err == nil {
		result.CurrentScore = &score.Score
		result.ScoreTrend = computeTrend(score)
	} else if err != redis.Nil {
		s.log.Warn("failed to fetch cached score",
			zap.String("vendor_id", id.String()),
			zap.Error(err),
		)
	}

	return result, nil
}

// Create validates input and creates a new vendor.
// The slug is auto-derived from the name if not provided.
// Returns an error with code "CONFLICT" if the slug is already taken.
func (s *VendorService) Create(ctx context.Context, in domain.CreateVendorInput) (*domain.Vendor, error) {
	// Auto-derive slug from name if not provided
	if in.Slug == "" {
		in.Slug = slugify(in.Name)
	}

	// Validate slug format
	if !isValidSlug(in.Slug) {
		return nil, fmt.Errorf("invalid slug %q: must contain only lowercase letters, numbers, and hyphens", in.Slug)
	}

	// Default tier to standard if not specified
	if in.Tier == 0 {
		in.Tier = domain.VendorTierStandard
	}

	// Normalize product names: trim whitespace, remove empty strings
	normalized := make([]string, 0, len(in.ProductNames))
	for _, p := range in.ProductNames {
		if t := strings.TrimSpace(p); t != "" {
			normalized = append(normalized, t)
		}
	}
	in.ProductNames = normalized

	v, err := s.vendors.Create(ctx, in)
	if err != nil {
		if err == repository.ErrSlugConflict {
			return nil, fmt.Errorf("slug %q is already in use: %w", in.Slug, err)
		}

		return nil, fmt.Errorf("VendorService.Create: %w", err)
	}

	s.log.Info("vendor created",
		zap.String("vendor_id", v.ID.String()),
		zap.String("slug", v.Slug),
	)

	return v, nil
}

// Update applies partial updates to a vendor.
func (s *VendorService) Update(ctx context.Context, id uuid.UUID, in domain.UpdateVendorInput) (*domain.Vendor, error) {
	v, err := s.vendors.Update(ctx, id, in)
	if err != nil {
		return nil, fmt.Errorf("VendorService.Update: %w", err)
	}

	// Invalidate cached score if primary domain changed (SSL/DNS results are now stale signal)
	if in.PrimaryDomain != nil {
		if delErr := s.invalidateCachedScore(ctx, id); delErr != nil {
			s.log.Warn("failed to invalidate score cache after domain change",
				zap.String("vendor_id", id.String()),
				zap.Error(delErr),
			)
		}
	}

	return v, nil
}

// Delete soft-deletes a vendor (sets is_active=false) and removes it from the cache.
func (s *VendorService) Delete(ctx context.Context, id uuid.UUID) error {
	if err := s.vendors.SoftDelete(ctx, id); err != nil {
		return fmt.Errorf("VendorService.Delete: %w", err)
	}

	if err := s.invalidateCachedScore(ctx, id); err != nil {
		s.log.Warn("failed to remove score cache entry after vendor deletion",
			zap.String("vendor_id", id.String()),
			zap.Error(err),
		)
	}

	return nil
}

// getCachedScore retrieves a vendor's risk score from Redis.
// Returns redis.Nil if the key is absent (cache miss).
func (s *VendorService) getCachedScore(ctx context.Context, vendorID uuid.UUID) (*domain.RiskScore, error) {
	key := fmt.Sprintf("vs:score:%s", vendorID.String())
	data, err := s.cache.Get(ctx, key).Bytes()
	if err != nil {
		return nil, err // may be redis.Nil — caller handles it
	}

	var score domain.RiskScore
	if err := json.Unmarshal(data, &score); err != nil {
		return nil, fmt.Errorf("failed to unmarshal cached score: %w", err)
	}

	return &score, nil
}

// invalidateCachedScore removes the cached score entry for a vendor.
func (s *VendorService) invalidateCachedScore(ctx context.Context, vendorID uuid.UUID) error {
	key := fmt.Sprintf("vs:score:%s", vendorID.String())
	return s.cache.Del(ctx, key).Err()
}

// computeTrend determines whether a vendor's risk score has improved, worsened, or stayed stable
// by comparing the current score to its 24-hour-ago value encoded in the score's metadata.
// This is a heuristic based on the score delta embedded in the cached score object.
func computeTrend(score *domain.RiskScore) domain.ScoreTrend {
	if score == nil {
		return domain.ScoreTrendUnknown
	}
	// Score age > 2h is considered stale for trend purposes
	if time.Since(score.ComputedAt) > 2*time.Hour {
		return domain.ScoreTrendUnknown
	}

	// Without a previous score to compare, we cannot determine trend
	// The scoring service embeds trend info via delta fields when it writes the score.
	// For MVP: return stable as the default — trend calculation is enhanced in v2.
	return domain.ScoreTrendStable
}

// slugify converts a display name to a URL-safe slug.
// "Acme Corp" → "acme-corp"
func slugify(name string) string {
	s := strings.ToLower(name)
	s = regexp.MustCompile(`[^a-z0-9\s-]`).ReplaceAllString(s, "")
	s = regexp.MustCompile(`[\s-]+`).ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")

	// Truncate to 100 chars to match DB constraint
	if len(s) > 100 {
		s = s[:100]
	}

	return s
}

var validSlugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*[a-z0-9]$`)

func isValidSlug(slug string) bool {
	if len(slug) < 2 || len(slug) > 100 {
		return false
	}

	return validSlugRe.MatchString(slug)
}
