package service_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/kosamrv-ux/vendorshield/internal/domain"
	"github.com/kosamrv-ux/vendorshield/internal/service"
)

// stubScoreRepository implements ScoreRepository for testing.
type stubScoreRepository struct {
	scores       map[uuid.UUID]*domain.RiskScore
	cveCounts    map[uuid.UUID]map[string]int
	writtenScore *domain.RiskScore
}

func newStubScoreRepository() *stubScoreRepository {
	return &stubScoreRepository{
		scores:    make(map[uuid.UUID]*domain.RiskScore),
		cveCounts: make(map[uuid.UUID]map[string]int),
	}
}

func (s *stubScoreRepository) GetLatestScore(_ context.Context, vendorID uuid.UUID) (*domain.RiskScore, error) {
	score, ok := s.scores[vendorID]
	if !ok {
		return nil, nil
	}

	return score, nil
}

func (s *stubScoreRepository) GetScoreHistory(
	_ context.Context,
	vendorID uuid.UUID,
	_, _ time.Time,
	_ string,
) ([]domain.ScoreHistoryPoint, error) {
	if score, ok := s.scores[vendorID]; ok {
		return []domain.ScoreHistoryPoint{
			{T: score.ComputedAt, Score: float64(score.Score)},
		}, nil
	}

	return []domain.ScoreHistoryPoint{}, nil
}

func (s *stubScoreRepository) WriteScore(_ context.Context, score domain.RiskScore) error {
	s.writtenScore = &score
	s.scores[score.VendorID] = &score

	return nil
}

func (s *stubScoreRepository) CountCVEsBySeverity(
	_ context.Context,
	vendorID uuid.UUID,
	_ time.Time,
) (map[string]int, error) {
	if counts, ok := s.cveCounts[vendorID]; ok {
		return counts, nil
	}

	return map[string]int{}, nil
}

func (s *stubScoreRepository) GetRecentCVEs(
	_ context.Context,
	_ uuid.UUID,
	_ time.Time,
) ([]domain.CveRecord, error) {
	return []domain.CveRecord{}, nil
}

func TestScoreService_ComputeAndSave_ZeroCVEs(t *testing.T) {
	t.Parallel()

	repo := newStubScoreRepository()
	svc := service.NewScoreService(repo, nil, zap.NewNop())
	vendorID := uuid.New()

	score, err := svc.ComputeAndSave(context.Background(), vendorID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// With no CVEs, DNS issues, SSL issues, or breaches, score should be 0
	if score.Score != 0.0 {
		t.Errorf("expected score=0, got %f", score.Score)
	}

	if score.CriticalCVECount != 0 {
		t.Errorf("expected 0 critical CVEs, got %d", score.CriticalCVECount)
	}
}

func TestScoreService_ComputeAndSave_WithCriticalCVEs(t *testing.T) {
	t.Parallel()

	repo := newStubScoreRepository()
	svc := service.NewScoreService(repo, nil, zap.NewNop())
	vendorID := uuid.New()

	// Inject CVE counts for this vendor
	repo.cveCounts[vendorID] = map[string]int{
		"CRITICAL": 3,
		"HIGH":     2,
		"MEDIUM":   5,
	}

	score, err := svc.ComputeAndSave(context.Background(), vendorID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if score.Score <= 0 {
		t.Errorf("expected positive score with critical CVEs, got %f", score.Score)
	}

	if score.CriticalCVECount != 3 {
		t.Errorf("expected 3 critical CVEs, got %d", score.CriticalCVECount)
	}

	if score.HighCVECount != 2 {
		t.Errorf("expected 2 high CVEs, got %d", score.HighCVECount)
	}

	if score.Score > 100.0 {
		t.Errorf("score exceeded maximum 100.0: got %f", score.Score)
	}

	if repo.writtenScore == nil {
		t.Fatal("expected score to be written to repository")
	}

	if repo.writtenScore.VendorID != vendorID {
		t.Errorf("written score has wrong vendor_id: got %v, want %v",
			repo.writtenScore.VendorID, vendorID)
	}
}

func TestScoreService_GetHistory_RejectsReversedRange(t *testing.T) {
	t.Parallel()

	repo := newStubScoreRepository()
	svc := service.NewScoreService(repo, nil, zap.NewNop())

	now := time.Now()
	// from > to — should error
	_, err := svc.GetHistory(context.Background(), uuid.New(),
		now, now.Add(-24*time.Hour), "1h")
	if err == nil {
		t.Fatal("expected error for reversed time range, got nil")
	}
}

func TestScoreService_GetHistory_RejectsExcessiveRange(t *testing.T) {
	t.Parallel()

	repo := newStubScoreRepository()
	svc := service.NewScoreService(repo, nil, zap.NewNop())

	now := time.Now()
	twoYearsAgo := now.Add(-2 * 365 * 24 * time.Hour)
	_, err := svc.GetHistory(context.Background(), uuid.New(), twoYearsAgo, now, "1d")
	if err == nil {
		t.Fatal("expected error for >365 day range, got nil")
	}
}
