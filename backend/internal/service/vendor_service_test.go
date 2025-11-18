package service_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"

	"github.com/kosamrv-ux/vendorshield/internal/domain"
	"github.com/kosamrv-ux/vendorshield/internal/repository"
	"github.com/kosamrv-ux/vendorshield/internal/service"
)

// ── Test doubles (in-memory stubs) ─────────────────────────────────────────

type stubVendorRepo struct {
	vendors map[uuid.UUID]*domain.Vendor
	bySlug  map[string]*domain.Vendor
	nextErr error
}

func newStubVendorRepo() *stubVendorRepo {
	return &stubVendorRepo{
		vendors: make(map[uuid.UUID]*domain.Vendor),
		bySlug:  make(map[string]*domain.Vendor),
	}
}

func (s *stubVendorRepo) List(_ context.Context, f domain.VendorFilter) ([]domain.Vendor, int, error) {
	if s.nextErr != nil {
		return nil, 0, s.nextErr
	}
	result := make([]domain.Vendor, 0, len(s.vendors))
	for _, v := range s.vendors {
		if f.IsActive != nil && v.IsActive != *f.IsActive {
			continue
		}
		result = append(result, *v)
	}
	return result, len(result), nil
}

func (s *stubVendorRepo) GetByID(_ context.Context, id uuid.UUID) (*domain.Vendor, error) {
	if s.nextErr != nil {
		return nil, s.nextErr
	}
	v, ok := s.vendors[id]
	if !ok {
		return nil, repository.ErrNotFound
	}
	return v, nil
}

func (s *stubVendorRepo) GetBySlug(_ context.Context, slug string) (*domain.Vendor, error) {
	if s.nextErr != nil {
		return nil, s.nextErr
	}
	v, ok := s.bySlug[slug]
	if !ok {
		return nil, repository.ErrNotFound
	}
	return v, nil
}

func (s *stubVendorRepo) Create(_ context.Context, in domain.CreateVendorInput) (*domain.Vendor, error) {
	if s.nextErr != nil {
		return nil, s.nextErr
	}
	if _, ok := s.bySlug[in.Slug]; ok {
		return nil, repository.ErrSlugConflict
	}
	v := &domain.Vendor{
		ID:            uuid.New(),
		Name:          in.Name,
		Slug:          in.Slug,
		WebsiteURL:    in.WebsiteURL,
		PrimaryDomain: in.PrimaryDomain,
		ProductNames:  in.ProductNames,
		Tier:          in.Tier,
		Tags:          in.Tags,
		Notes:         in.Notes,
		IsActive:      true,
		CreatedAt:     time.Now(),
		UpdatedAt:     time.Now(),
	}
	s.vendors[v.ID] = v
	s.bySlug[v.Slug] = v
	return v, nil
}

func (s *stubVendorRepo) Update(_ context.Context, id uuid.UUID, in domain.UpdateVendorInput) (*domain.Vendor, error) {
	if s.nextErr != nil {
		return nil, s.nextErr
	}
	v, ok := s.vendors[id]
	if !ok {
		return nil, repository.ErrNotFound
	}
	if in.Name != nil {
		v.Name = *in.Name
	}
	if in.IsActive != nil {
		v.IsActive = *in.IsActive
	}
	v.UpdatedAt = time.Now()
	return v, nil
}

func (s *stubVendorRepo) SoftDelete(_ context.Context, id uuid.UUID) error {
	if s.nextErr != nil {
		return s.nextErr
	}
	if _, ok := s.vendors[id]; !ok {
		return repository.ErrNotFound
	}
	s.vendors[id].IsActive = false
	return nil
}

// stubScoreRepo satisfies the ScoreRepo interface with no-op implementations.
type stubScoreRepo struct{}

func (s *stubScoreRepo) GetLatestScore(_ context.Context, _ uuid.UUID) (*domain.RiskScore, error) {
	return nil, redis.Nil
}

// ── Tests ────────────────────────────────────────────────────────────────────

func newTestVendorService(repo *stubVendorRepo) *service.VendorService {
	// Use a nil Redis client — the service handles redis.Nil gracefully
	return service.NewVendorService(repo, &stubScoreRepo{}, nil, zap.NewNop())
}

func TestVendorService_Create_AutoDerivesSlug(t *testing.T) {
	t.Parallel()

	repo := newStubVendorRepo()
	svc := newTestVendorService(repo)

	vendor, err := svc.Create(context.Background(), domain.CreateVendorInput{
		Name:          "Acme Corporation",
		WebsiteURL:    "https://acme.example.com",
		PrimaryDomain: "acme.example.com",
		Tier:          domain.VendorTierStandard,
	})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	if vendor.Slug != "acme-corporation" {
		t.Errorf("expected slug 'acme-corporation', got %q", vendor.Slug)
	}
}

func TestVendorService_Create_RejectsSlugConflict(t *testing.T) {
	t.Parallel()

	repo := newStubVendorRepo()
	svc := newTestVendorService(repo)
	ctx := context.Background()

	// Create first vendor
	_, err := svc.Create(ctx, domain.CreateVendorInput{
		Name:          "Acme Corp",
		Slug:          "acme-corp",
		WebsiteURL:    "https://acme.com",
		PrimaryDomain: "acme.com",
		Tier:          domain.VendorTierStandard,
	})
	if err != nil {
		t.Fatalf("first create failed: %v", err)
	}

	// Attempt to create a second vendor with the same slug
	_, err = svc.Create(ctx, domain.CreateVendorInput{
		Name:          "Another Acme",
		Slug:          "acme-corp",
		WebsiteURL:    "https://acme2.com",
		PrimaryDomain: "acme2.com",
		Tier:          domain.VendorTierStandard,
	})
	if err == nil {
		t.Fatal("expected conflict error, got nil")
	}
}

func TestVendorService_Create_NormalizesProductNames(t *testing.T) {
	t.Parallel()

	repo := newStubVendorRepo()
	svc := newTestVendorService(repo)

	vendor, err := svc.Create(context.Background(), domain.CreateVendorInput{
		Name:          "WidgetCo",
		WebsiteURL:    "https://widgetco.io",
		PrimaryDomain: "widgetco.io",
		Tier:          domain.VendorTierImportant,
		ProductNames:  []string{"  WidgetDB  ", "", "WidgetProxy", "   "},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Empty and whitespace-only entries should be stripped
	if len(vendor.ProductNames) != 2 {
		t.Errorf("expected 2 product names after normalization, got %d: %v",
			len(vendor.ProductNames), vendor.ProductNames)
	}
}

func TestVendorService_Delete_SoftDeletes(t *testing.T) {
	t.Parallel()

	repo := newStubVendorRepo()
	svc := newTestVendorService(repo)
	ctx := context.Background()

	vendor, err := svc.Create(ctx, domain.CreateVendorInput{
		Name:          "DeleteMe Inc",
		WebsiteURL:    "https://deleteme.io",
		PrimaryDomain: "deleteme.io",
		Tier:          domain.VendorTierStandard,
	})
	if err != nil {
		t.Fatalf("setup create failed: %v", err)
	}

	if err := svc.Delete(ctx, vendor.ID); err != nil {
		t.Fatalf("delete failed: %v", err)
	}

	stored, ok := repo.vendors[vendor.ID]
	if !ok {
		t.Fatal("vendor was hard-deleted; expected soft-delete")
	}
	if stored.IsActive {
		t.Error("expected is_active=false after delete")
	}
}

func TestVendorService_Delete_NotFound(t *testing.T) {
	t.Parallel()

	repo := newStubVendorRepo()
	svc := newTestVendorService(repo)

	err := svc.Delete(context.Background(), uuid.New())
	if err == nil {
		t.Fatal("expected error deleting non-existent vendor")
	}
}
