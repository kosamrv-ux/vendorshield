package service_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/kosamrv-ux/vendorshield/internal/domain"
	"github.com/kosamrv-ux/vendorshield/internal/service"
)

var errNotFoundStub = errors.New("not found")

// ── In-memory alert repository stub ─────────────────────────────────────────

type memAlertRepo struct {
	policies []domain.AlertPolicy
	created  []*domain.Alert
}

func (m *memAlertRepo) ListPolicies(_ context.Context, vendorID *uuid.UUID) ([]domain.AlertPolicy, error) {
	out := []domain.AlertPolicy{}
	for _, p := range m.policies {
		if p.VendorID == nil || (vendorID != nil && *p.VendorID == *vendorID) {
			out = append(out, p)
		}
	}
	return out, nil
}

func (m *memAlertRepo) CreateAlert(_ context.Context, a domain.Alert) (*domain.Alert, error) {
	if a.ID == uuid.Nil {
		a.ID = uuid.New()
	}
	a.CreatedAt = time.Now()
	m.created = append(m.created, &a)
	return &a, nil
}

func (m *memAlertRepo) ListAlerts(
	_ context.Context,
	_ *uuid.UUID,
	_ *domain.AlertStatus,
	_, _ int,
) ([]domain.Alert, int, error) {
	out := make([]domain.Alert, len(m.created))
	for i, a := range m.created {
		out[i] = *a
	}
	return out, len(out), nil
}

func (m *memAlertRepo) AcknowledgeAlert(
	_ context.Context,
	alertID, _ uuid.UUID,
	note *string,
) (*domain.Alert, error) {
	for _, a := range m.created {
		if a.ID == alertID {
			a.Status = domain.AlertStatusAcknowledged
			now := time.Now()
			a.AcknowledgedAt = &now
			a.AckNote = note
			return a, nil
		}
	}
	return nil, errNotFoundStub
}

// ── Factories ─────────────────────────────────────────────────────────────────

func thresholdPolicy(vendorID *uuid.UUID, threshold float64) domain.AlertPolicy {
	t := threshold
	vid := vendorID
	return domain.AlertPolicy{
		ID:             uuid.New(),
		VendorID:       vid,
		Name:           "High Risk",
		PolicyType:     domain.PolicyTypeThreshold,
		Metric:         domain.AlertMetricRiskScore,
		ThresholdValue: &t,
		Channels:       []domain.AlertChannel{{Type: "noop"}},
		IsEnabled:      true,
		CreatedAt:      time.Now(),
		UpdatedAt:      time.Now(),
	}
}

func riskScore(vendorID uuid.UUID, score float64) domain.RiskScore {
	return domain.RiskScore{
		VendorID:   vendorID,
		Score:      score,
		ComputedAt: time.Now(),
	}
}

// ── Tests ─────────────────────────────────────────────────────────────────────

func TestAlertService_EvaluatePolicies_NoTrigger(t *testing.T) {
	vid := uuid.New()
	repo := &memAlertRepo{
		policies: []domain.AlertPolicy{thresholdPolicy(&vid, 75.0)},
	}
	svc := service.NewAlertService(repo, zap.NewNop())

	if err := svc.EvaluatePoliciesForVendor(context.Background(), vid, &domain.RiskScore{
		VendorID: vid, Score: 50.0, ComputedAt: time.Now(),
	}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(repo.created) != 0 {
		t.Errorf("expected 0 alerts, got %d", len(repo.created))
	}
}

func TestAlertService_EvaluatePolicies_TriggersAboveThreshold(t *testing.T) {
	vid := uuid.New()
	repo := &memAlertRepo{
		policies: []domain.AlertPolicy{thresholdPolicy(&vid, 70.0)},
	}
	svc := service.NewAlertService(repo, zap.NewNop())

	score := riskScore(vid, 82.5)
	if err := svc.EvaluatePoliciesForVendor(context.Background(), vid, &score); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(repo.created) != 1 {
		t.Fatalf("expected 1 alert, got %d", len(repo.created))
	}

	alert := repo.created[0]
	if alert.VendorID != vid {
		t.Errorf("alert vendor ID = %q, want %q", alert.VendorID, vid)
	}
	if alert.Status != domain.AlertStatusOpen {
		t.Errorf("alert status = %q, want %q", alert.Status, domain.AlertStatusOpen)
	}
	if alert.Severity != domain.AlertSeverityCritical {
		t.Errorf("expected critical severity for score 82.5, got %q", alert.Severity)
	}
}

func TestAlertService_EvaluatePolicies_InactivePolicyNotFired(t *testing.T) {
	vid := uuid.New()
	p := thresholdPolicy(&vid, 50.0)
	p.IsEnabled = false

	repo := &memAlertRepo{policies: []domain.AlertPolicy{p}}
	svc := service.NewAlertService(repo, zap.NewNop())

	score := riskScore(vid, 99.9)
	if err := svc.EvaluatePoliciesForVendor(context.Background(), vid, &score); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(repo.created) != 0 {
		t.Errorf("expected 0 alerts for inactive policy, got %d", len(repo.created))
	}
}

func TestAlertService_EvaluatePolicies_SeverityHigh(t *testing.T) {
	vid := uuid.New()
	repo := &memAlertRepo{
		policies: []domain.AlertPolicy{thresholdPolicy(&vid, 50.0)},
	}
	svc := service.NewAlertService(repo, zap.NewNop())

	score := riskScore(vid, 65.0) // 51–75 → high
	if err := svc.EvaluatePoliciesForVendor(context.Background(), vid, &score); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(repo.created) != 1 {
		t.Fatalf("expected 1 alert, got %d", len(repo.created))
	}
	if repo.created[0].Severity != domain.AlertSeverityHigh {
		t.Errorf("expected high severity for score 65.0, got %q", repo.created[0].Severity)
	}
}

func TestAlertService_AcknowledgeAlert(t *testing.T) {
	alertID := uuid.New()
	userID := uuid.New()
	repo := &memAlertRepo{
		created: []*domain.Alert{
			{ID: alertID, VendorID: uuid.New(), Status: domain.AlertStatusOpen},
		},
	}
	svc := service.NewAlertService(repo, zap.NewNop())

	if _, err := svc.AcknowledgeAlert(context.Background(), alertID, userID, nil); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if repo.created[0].Status != domain.AlertStatusAcknowledged {
		t.Errorf("expected acknowledged status, got %q", repo.created[0].Status)
	}
}
