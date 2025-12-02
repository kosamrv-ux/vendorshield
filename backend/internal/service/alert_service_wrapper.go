// alert_service_wrapper.go — adapts AlertService to the AlertSvc handler interface.
// This file adds the methods expected by AlertHandler that delegate to both
// the AlertService and the AlertRepository directly.
package service

import (
	"context"

	"github.com/google/uuid"

	"github.com/kosamrv-ux/vendorshield/internal/domain"
)

// ListAlerts delegates to the alert repository.
func (s *AlertService) ListAlerts(
	ctx context.Context,
	vendorID *uuid.UUID,
	status *domain.AlertStatus,
	page, perPage int,
) ([]domain.Alert, int, error) {
	return s.alerts.ListAlerts(ctx, vendorID, status, page, perPage)
}

// ListPolicies delegates to the alert repository.
func (s *AlertService) ListPolicies(ctx context.Context, vendorID *uuid.UUID) ([]domain.AlertPolicy, error) {
	return s.alerts.ListPolicies(ctx, vendorID)
}

// AcknowledgeAlert delegates to the alert repository.
func (s *AlertService) AcknowledgeAlert(
	ctx context.Context,
	alertID, userID uuid.UUID,
	note *string,
) (*domain.Alert, error) {
	return s.alerts.AcknowledgeAlert(ctx, alertID, userID, note)
}
