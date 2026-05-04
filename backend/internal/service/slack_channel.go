// Package service — slack_channel.go implements the AlertChannel interface
// for Slack Incoming Webhooks. This is the most common alerting channel for
// security and engineering teams.
//
// Integration model:
//   - Customer creates a Slack app and adds an Incoming Webhook for their channel
//   - The webhook URL is stored in the alert policy configuration
//   - Messages use Slack Block Kit for structured risk cards
//   - Severity colors: critical=red, high=orange, medium=yellow, low=green
package service

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"go.uber.org/zap"
)

// SlackChannel delivers alerts as Slack Block Kit messages.
type SlackChannel struct {
	client     *http.Client
	webhookURL string
	log        *zap.Logger
}

// NewSlackChannel creates a SlackChannel.
// webhookURL is the Slack Incoming Webhook URL for the target channel.
func NewSlackChannel(webhookURL string, log *zap.Logger) *SlackChannel {
	return &SlackChannel{
		client:     &http.Client{Timeout: 10 * time.Second},
		webhookURL: webhookURL,
		log:        log,
	}
}

// slackMessage is the Incoming Webhook request body.
type slackMessage struct {
	Text        string       `json:"text"`          // fallback for notifications
	Attachments []slackAttachment `json:"attachments"`
}

type slackAttachment struct {
	Color  string       `json:"color"`
	Blocks []slackBlock `json:"blocks"`
}

type slackBlock struct {
	Type string          `json:"type"`
	Text *slackTextObj   `json:"text,omitempty"`
	Fields []slackTextObj `json:"fields,omitempty"`
}

type slackTextObj struct {
	Type string `json:"type"` // "mrkdwn" | "plain_text"
	Text string `json:"text"`
}

// Send delivers an alert as a Slack Block Kit message.
func (c *SlackChannel) Send(ctx context.Context, alert AlertDispatch) error {
	color := severityColor(alert.Severity)

	statusEmoji := ":rotating_light:"
	if alert.Resolved {
		statusEmoji = ":white_check_mark:"
		color = "#36a64f"
	}

	headerText := fmt.Sprintf("%s *%s* — %s", statusEmoji, alert.VendorName, alert.Severity)
	if alert.Resolved {
		headerText = fmt.Sprintf("%s *%s* — Resolved", statusEmoji, alert.VendorName)
	}

	msg := slackMessage{
		Text: fmt.Sprintf("VendorShield alert: %s — %s (score: %.1f)", alert.VendorName, alert.Severity, alert.Score),
		Attachments: []slackAttachment{
			{
				Color: color,
				Blocks: []slackBlock{
					{
						Type: "section",
						Text: &slackTextObj{Type: "mrkdwn", Text: headerText},
					},
					{
						Type: "section",
						Fields: []slackTextObj{
							{Type: "mrkdwn", Text: fmt.Sprintf("*Risk Score*\n%.1f / 100", alert.Score)},
							{Type: "mrkdwn", Text: fmt.Sprintf("*Policy*\n%s", alert.PolicyName)},
							{Type: "mrkdwn", Text: fmt.Sprintf("*Details*\n%s", alert.Message)},
							{Type: "mrkdwn", Text: fmt.Sprintf("*Time*\n%s", time.Now().UTC().Format("2006-01-02 15:04 UTC"))},
						},
					},
					{
						Type: "section",
						Text: &slackTextObj{
							Type: "mrkdwn",
							Text: fmt.Sprintf("<%s|View in VendorShield>", alert.DashURL),
						},
					},
				},
			},
		},
	}

	body, err := json.Marshal(msg)
	if err != nil {
		return fmt.Errorf("slack marshal: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.webhookURL, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("slack request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.client.Do(req)
	if err != nil {
		return fmt.Errorf("slack send: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("slack returned %d", resp.StatusCode)
	}

	c.log.Info("slack alert sent",
		zap.String("vendor", alert.VendorName),
		zap.String("severity", alert.Severity),
		zap.Bool("resolved", alert.Resolved),
	)
	return nil
}

// severityColor returns the Slack attachment color for a severity level.
func severityColor(severity string) string {
	switch severity {
	case "critical":
		return "#dc2626" // red
	case "high":
		return "#ea580c" // orange
	case "medium":
		return "#ca8a04" // yellow
	default:
		return "#16a34a" // green
	}
}
