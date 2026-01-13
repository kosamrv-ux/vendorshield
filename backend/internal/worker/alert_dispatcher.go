package worker

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"go.uber.org/zap"

	"github.com/kosamrv-ux/vendorshield/internal/domain"
)

// AlertDispatcher delivers alert notifications to external channels.
// Supports Slack webhooks and PagerDuty Events API v2.
type AlertDispatcher struct {
	httpClient *http.Client
	log        *zap.Logger
}

// NewAlertDispatcher creates a new AlertDispatcher.
func NewAlertDispatcher(log *zap.Logger) *AlertDispatcher {
	return &AlertDispatcher{
		httpClient: &http.Client{
			Timeout: 10 * time.Second,
		},
		log: log,
	}
}

// Dispatch sends an alert to all configured channels for the given policy.
func (d *AlertDispatcher) Dispatch(ctx context.Context, alert domain.Alert, policy domain.AlertPolicy) error {
	var errs []error

	for _, ch := range policy.Channels {
		var err error
		switch ch.Type {
		case "slack":
			err = d.sendSlack(ctx, alert, ch.WebhookURL)
		case "pagerduty":
			err = d.sendPagerDuty(ctx, alert, ch.RoutingKey)
		case "email":
			// Email delivery handled by a separate SMTP worker; skip here
			d.log.Debug("skipping email channel (handled by SMTP worker)",
				zap.String("alert_id", alert.ID.String()))
		default:
			d.log.Warn("unknown alert channel type",
				zap.String("type", ch.Type),
				zap.String("alert_id", alert.ID.String()))
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("channel %s: %w", ch.Type, err))
		}
	}

	if len(errs) > 0 {
		return fmt.Errorf("AlertDispatcher.Dispatch partial failure: %v", errs)
	}
	return nil
}

// slackPayload is the incoming webhook message format.
type slackPayload struct {
	Text        string            `json:"text"`
	Attachments []slackAttachment `json:"attachments"`
}

type slackAttachment struct {
	Color  string       `json:"color"`
	Fields []slackField `json:"fields"`
}

type slackField struct {
	Title string `json:"title"`
	Value string `json:"value"`
	Short bool   `json:"short"`
}

// sendSlack posts an alert notification to a Slack incoming webhook URL.
func (d *AlertDispatcher) sendSlack(ctx context.Context, alert domain.Alert, webhookURL string) error {
	if webhookURL == "" {
		return fmt.Errorf("slack webhook URL is empty")
	}

	color := slackColorForSeverity(alert.Severity)

	payload := slackPayload{
		Text: fmt.Sprintf(":shield: *VendorShield Alert*: %s", alert.Title),
		Attachments: []slackAttachment{
			{
				Color: color,
				Fields: []slackField{
					{Title: "Severity", Value: string(alert.Severity), Short: true},
					{Title: "Status", Value: string(alert.Status), Short: true},
					{Title: "Vendor", Value: alert.VendorID.String(), Short: false},
					{Title: "Details", Value: alert.Message, Short: false},
				},
			},
		},
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("sendSlack marshal: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, webhookURL, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("sendSlack new request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := d.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("sendSlack HTTP error: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("sendSlack unexpected status: %d", resp.StatusCode)
	}

	d.log.Info("slack alert sent",
		zap.String("alert_id", alert.ID.String()),
		zap.String("severity", string(alert.Severity)))

	return nil
}

// pagerDutyEvent is the PagerDuty Events API v2 trigger payload.
type pagerDutyEvent struct {
	RoutingKey  string            `json:"routing_key"`
	EventAction string            `json:"event_action"`
	DedupKey    string            `json:"dedup_key"`
	Payload     pagerDutyPayload  `json:"payload"`
}

type pagerDutyPayload struct {
	Summary   string `json:"summary"`
	Severity  string `json:"severity"`
	Source    string `json:"source"`
	Timestamp string `json:"timestamp"`
}

// sendPagerDuty triggers a PagerDuty incident via the Events API v2.
func (d *AlertDispatcher) sendPagerDuty(ctx context.Context, alert domain.Alert, routingKey string) error {
	if routingKey == "" {
		return fmt.Errorf("pagerduty routing key is empty")
	}

	event := pagerDutyEvent{
		RoutingKey:  routingKey,
		EventAction: "trigger",
		DedupKey:    alert.ID.String(),
		Payload: pagerDutyPayload{
			Summary:   fmt.Sprintf("[VendorShield] %s: %s", alert.Severity, alert.Title),
			Severity:  pdSeverityForAlert(alert.Severity),
			Source:    "vendorshield",
			Timestamp: alert.CreatedAt.Format(time.RFC3339),
		},
	}

	body, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("sendPagerDuty marshal: %w", err)
	}

	const pdEventsURL = "https://events.pagerduty.com/v2/enqueue"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, pdEventsURL, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("sendPagerDuty new request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := d.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("sendPagerDuty HTTP error: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		return fmt.Errorf("sendPagerDuty unexpected status: %d", resp.StatusCode)
	}

	d.log.Info("pagerduty event sent",
		zap.String("alert_id", alert.ID.String()),
		zap.String("severity", string(alert.Severity)))

	return nil
}

func slackColorForSeverity(sev domain.AlertSeverity) string {
	switch sev {
	case domain.AlertSeverityCritical:
		return "#CC0000"
	case domain.AlertSeverityHigh:
		return "#FF6600"
	case domain.AlertSeverityMedium:
		return "#FFCC00"
	default:
		return "#36a64f"
	}
}

func pdSeverityForAlert(sev domain.AlertSeverity) string {
	switch sev {
	case domain.AlertSeverityCritical:
		return "critical"
	case domain.AlertSeverityHigh:
		return "error"
	case domain.AlertSeverityMedium:
		return "warning"
	default:
		return "info"
	}
}
