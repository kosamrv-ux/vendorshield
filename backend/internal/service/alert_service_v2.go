// Package service — alert_service_v2.go adds webhook fan-out integration
// to the alert service. When an alert fires, the WebhookService.Enqueue
// method is called to notify registered customer endpoints.
package service

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"go.uber.org/zap"
)

// WebhookEnqueuer is the interface for enqueuing webhook delivery events.
type WebhookEnqueuer interface {
	Enqueue(ctx context.Context, orgID uuid.UUID, eventType string, payload any) error
}

// AlertWebhookIntegration wires alert firing to webhook delivery.
type AlertWebhookIntegration struct {
	webhooks WebhookEnqueuer
	log      *zap.Logger
}

// NewAlertWebhookIntegration creates the integration.
func NewAlertWebhookIntegration(webhooks WebhookEnqueuer, log *zap.Logger) *AlertWebhookIntegration {
	return &AlertWebhookIntegration{webhooks: webhooks, log: log}
}

// OnAlertFired is called after an alert event is stored. It enqueues webhook
// deliveries for the firing org.
func (i *AlertWebhookIntegration) OnAlertFired(ctx context.Context, orgID uuid.UUID, alert AlertFiredPayload) {
	eventType := alertEventType(alert.Severity)

	payload := map[string]any{
		"alert_id":    alert.AlertID,
		"vendor_id":   alert.VendorID,
		"vendor_name": alert.VendorName,
		"severity":    alert.Severity,
		"risk_score":  alert.Score,
		"message":     alert.Message,
		"fired_at":    alert.FiredAt,
	}

	if err := i.webhooks.Enqueue(ctx, orgID, eventType, payload); err != nil {
		i.log.Error("webhook enqueue after alert failed",
			zap.String("org_id", orgID.String()),
			zap.String("event_type", eventType),
			zap.Error(err),
		)
	}
}

// AlertFiredPayload carries the alert event data for webhook delivery.
type AlertFiredPayload struct {
	AlertID    string
	VendorID   string
	VendorName string
	Severity   string
	Score      float64
	Message    string
	FiredAt    fmt.Stringer
}

// alertEventType maps alert severity to a webhook event type.
func alertEventType(severity string) string {
	switch severity {
	case "critical", "high":
		return EventRiskScoreChanged
	default:
		return EventRiskScoreChanged
	}
}
