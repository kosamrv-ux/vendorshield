package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/kosamrv-ux/vendorshield/internal/domain"
)

// AlertRepo is the subset of alert repository methods the AlertService requires.
type AlertRepo interface {
	ListPolicies(ctx context.Context, vendorID *uuid.UUID) ([]domain.AlertPolicy, error)
	CreateAlert(ctx context.Context, a domain.Alert) (*domain.Alert, error)
	ListAlerts(ctx context.Context, vendorID *uuid.UUID, status *domain.AlertStatus, page, perPage int) ([]domain.Alert, int, error)
	AcknowledgeAlert(ctx context.Context, alertID, userID uuid.UUID, note *string) (*domain.Alert, error)
}

// AlertService handles alert policy evaluation and notification dispatch.
type AlertService struct {
	alerts  AlertRepo
	log     *zap.Logger
	httpCli *http.Client
}

// NewAlertService creates a new AlertService.
func NewAlertService(alerts AlertRepo, log *zap.Logger) *AlertService {
	return &AlertService{
		alerts:  alerts,
		log:     log,
		httpCli: &http.Client{Timeout: 10 * time.Second},
	}
}

// EvaluatePoliciesForVendor evaluates all applicable alert policies for a vendor
// against the given risk score. Fires alerts for any policies whose conditions are met.
// This is called asynchronously after each score recomputation.
func (s *AlertService) EvaluatePoliciesForVendor(
	ctx context.Context,
	vendorID uuid.UUID,
	score *domain.RiskScore,
) error {
	policies, err := s.alerts.ListPolicies(ctx, &vendorID)
	if err != nil {
		return fmt.Errorf("AlertService.EvaluatePolicies list: %w", err)
	}

	for _, policy := range policies {
		triggered, severity, triggerValue := s.evaluatePolicy(policy, score)
		if !triggered {
			continue
		}

		alert := domain.Alert{
			VendorID:     vendorID,
			PolicyID:     policy.ID,
			Severity:     severity,
			Status:       domain.AlertStatusOpen,
			Title:        buildAlertTitle(policy, score),
			Message:      buildAlertMessage(policy, score, triggerValue),
			TriggerValue: &triggerValue,
		}

		created, err := s.alerts.CreateAlert(ctx, alert)
		if err != nil {
			s.log.Error("failed to create alert",
				zap.Error(err),
				zap.String("policy_id", policy.ID.String()),
				zap.String("vendor_id", vendorID.String()),
			)
			continue
		}

		s.log.Info("alert triggered",
			zap.String("alert_id", created.ID.String()),
			zap.String("vendor_id", vendorID.String()),
			zap.String("policy", policy.Name),
			zap.Float64("trigger_value", triggerValue),
		)

		// Dispatch notifications asynchronously
		go s.dispatch(created, policy)
	}

	return nil
}

// evaluatePolicy checks whether a policy's condition is met by the current score.
// Returns (triggered, severity, triggerValue).
func (s *AlertService) evaluatePolicy(
	policy domain.AlertPolicy,
	score *domain.RiskScore,
) (triggered bool, severity domain.AlertSeverity, triggerValue float64) {
	switch policy.Metric {
	case domain.AlertMetricRiskScore:
		triggerValue = score.Score
	case domain.AlertMetricCVECritical:
		triggerValue = float64(score.CriticalCVECount)
	case domain.AlertMetricCVEHigh:
		triggerValue = float64(score.HighCVECount)
	case domain.AlertMetricSSLExpiryDays:
		triggerValue = float64(score.OpenSSLIssues)
	default:
		return false, "", 0
	}

	switch policy.PolicyType {
	case domain.PolicyTypeThreshold:
		if policy.ThresholdValue == nil {
			return false, "", 0
		}
		triggered = triggerValue >= *policy.ThresholdValue
	case domain.PolicyTypeFirstOccurrence:
		// Fire if the count just went from 0 to non-zero
		// (simplified: check if value > 0 — deduplication is Redis-based)
		triggered = triggerValue > 0
	default:
		return false, "", 0
	}

	if !triggered {
		return false, "", 0
	}

	severity = scoreSeverity(score.Score)
	return true, severity, triggerValue
}

// dispatch sends an alert notification to all configured channels.
func (s *AlertService) dispatch(alert *domain.Alert, policy domain.AlertPolicy) {
	for _, ch := range policy.Channels {
		switch ch.Type {
		case "slack":
			if err := s.sendSlack(ch.WebhookURL, alert, policy.Name); err != nil {
				s.log.Warn("slack delivery failed",
					zap.Error(err),
					zap.String("alert_id", alert.ID.String()),
				)
			}
		case "pagerduty":
			s.log.Info("PagerDuty delivery not yet implemented",
				zap.String("alert_id", alert.ID.String()),
			)
		case "email":
			s.log.Info("Email delivery not yet implemented",
				zap.String("alert_id", alert.ID.String()),
			)
		}
	}
}

// sendSlack delivers an alert notification to a Slack webhook URL.
func (s *AlertService) sendSlack(webhookURL string, alert *domain.Alert, policyName string) error {
	if webhookURL == "" || webhookURL == "https://hooks.slack.com/placeholder" {
		s.log.Debug("skipping Slack delivery: no real webhook URL configured")
		return nil
	}

	payload := map[string]interface{}{
		"text": fmt.Sprintf(":shield: *VendorShield Alert*\n*Policy:* %s\n*Severity:* %s\n*Message:* %s",
			policyName, string(alert.Severity), alert.Message),
		"attachments": []map[string]interface{}{
			{
				"color": slackColorForSeverity(alert.Severity),
				"fields": []map[string]string{
					{"title": "Alert ID", "value": alert.ID.String(), "short": "true"},
					{"title": "Triggered", "value": alert.CreatedAt.Format(time.RFC1123), "short": "true"},
				},
			},
		},
	}

	body, _ := json.Marshal(payload)
	resp, err := s.httpCli.Post(webhookURL, "application/json", strings.NewReader(string(body)))
	if err != nil {
		return fmt.Errorf("sendSlack HTTP: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		return fmt.Errorf("sendSlack: Slack returned %d", resp.StatusCode)
	}

	return nil
}

func buildAlertTitle(policy domain.AlertPolicy, score *domain.RiskScore) string {
	return fmt.Sprintf("[%s] %s — score %.1f", strings.ToUpper(string(scoreSeverity(score.Score))),
		policy.Name, score.Score)
}

func buildAlertMessage(policy domain.AlertPolicy, score *domain.RiskScore, triggerValue float64) string {
	return fmt.Sprintf(
		"Alert policy '%s' triggered: metric '%s' = %.1f (threshold: %.1f). Composite risk score: %.1f.",
		policy.Name,
		string(policy.Metric),
		triggerValue,
		derefFloat(policy.ThresholdValue),
		score.Score,
	)
}

func scoreSeverity(score float64) domain.AlertSeverity {
	switch {
	case score >= 76:
		return domain.AlertSeverityCritical
	case score >= 51:
		return domain.AlertSeverityHigh
	case score >= 26:
		return domain.AlertSeverityMedium
	default:
		return domain.AlertSeverityLow
	}
}

func slackColorForSeverity(s domain.AlertSeverity) string {
	switch s {
	case domain.AlertSeverityCritical:
		return "danger"
	case domain.AlertSeverityHigh:
		return "#ff6600"
	case domain.AlertSeverityMedium:
		return "warning"
	default:
		return "#36a64f"
	}
}

func derefFloat(p *float64) float64 {
	if p == nil {
		return 0
	}
	return *p
}
