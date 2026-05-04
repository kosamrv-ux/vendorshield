// Package service — pagerduty_channel.go implements the AlertChannel interface
// for PagerDuty Events API v2. This is the primary on-call escalation channel
// for customers with SRE/security-ops teams.
//
// Integration model:
//   - Each alert policy can be configured with a PagerDuty routing key
//   - Critical/High severity → trigger a PagerDuty incident
//   - Score improvement below threshold → auto-resolve the incident
//   - Dedup key = vendor_id + policy_id to prevent duplicate incidents
//
// Docs: https://developer.pagerduty.com/docs/events-api-v2/trigger-events/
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

const pagerDutyEventsURL = "https://events.pagerduty.com/v2/enqueue"

// PagerDutyChannel delivers alerts to PagerDuty Events API v2.
type PagerDutyChannel struct {
	client     *http.Client
	routingKey string
	log        *zap.Logger
}

// NewPagerDutyChannel creates a PagerDutyChannel.
// routingKey is the PagerDuty "Integration Key" for the service.
func NewPagerDutyChannel(routingKey string, log *zap.Logger) *PagerDutyChannel {
	return &PagerDutyChannel{
		client:     &http.Client{Timeout: 10 * time.Second},
		routingKey: routingKey,
		log:        log,
	}
}

// pdPayload is the Events API v2 request body.
type pdPayload struct {
	RoutingKey  string         `json:"routing_key"`
	EventAction string         `json:"event_action"` // "trigger" | "resolve" | "acknowledge"
	DedupKey    string         `json:"dedup_key"`
	Payload     pdEventPayload `json:"payload"`
	Client      string         `json:"client,omitempty"`
	ClientURL   string         `json:"client_url,omitempty"`
	Links       []pdLink       `json:"links,omitempty"`
}

type pdEventPayload struct {
	Summary   string            `json:"summary"`
	Source    string            `json:"source"`
	Severity  string            `json:"severity"`  // critical, error, warning, info
	Timestamp string            `json:"timestamp"`
	Component string            `json:"component,omitempty"`
	Group     string            `json:"group,omitempty"`
	Class     string            `json:"class,omitempty"`
	CustomDetails map[string]any `json:"custom_details,omitempty"`
}

type pdLink struct {
	Href string `json:"href"`
	Text string `json:"text"`
}

// AlertDispatch carries the alert data needed by this channel.
type AlertDispatch struct {
	VendorID   string
	VendorName string
	PolicyID   string
	PolicyName string
	Severity   string // "critical" | "high" | "medium" | "low"
	Score      float64
	Message    string
	Resolved   bool
	DashURL    string
}

// Send triggers or resolves a PagerDuty incident for the given alert.
func (c *PagerDutyChannel) Send(ctx context.Context, alert AlertDispatch) error {
	dedupKey := fmt.Sprintf("vendorshield-%s-%s", alert.VendorID, alert.PolicyID)

	action := "trigger"
	if alert.Resolved {
		action = "resolve"
	}

	severity := mapSeverity(alert.Severity)

	p := pdPayload{
		RoutingKey:  c.routingKey,
		EventAction: action,
		DedupKey:    dedupKey,
		Payload: pdEventPayload{
			Summary:   fmt.Sprintf("[VendorShield] %s — %s (score: %.1f)", alert.Severity, alert.VendorName, alert.Score),
			Source:    "vendorshield",
			Severity:  severity,
			Timestamp: time.Now().UTC().Format(time.RFC3339),
			Component: alert.VendorName,
			Group:     "vendor-risk",
			Class:     "risk-score",
			CustomDetails: map[string]any{
				"vendor_id":   alert.VendorID,
				"vendor_name": alert.VendorName,
				"policy":      alert.PolicyName,
				"risk_score":  alert.Score,
				"message":     alert.Message,
			},
		},
		Client:    "VendorShield",
		ClientURL: alert.DashURL,
		Links: []pdLink{
			{Href: alert.DashURL, Text: "View vendor in VendorShield"},
		},
	}

	body, err := json.Marshal(p)
	if err != nil {
		return fmt.Errorf("pagerduty marshal: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, pagerDutyEventsURL, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("pagerduty request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.client.Do(req)
	if err != nil {
		return fmt.Errorf("pagerduty send: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusAccepted {
		return fmt.Errorf("pagerduty returned %d", resp.StatusCode)
	}

	c.log.Info("pagerduty event sent",
		zap.String("action", action),
		zap.String("dedup_key", dedupKey),
		zap.String("vendor", alert.VendorName),
	)
	return nil
}

// mapSeverity converts VendorShield severity levels to PagerDuty severity.
func mapSeverity(s string) string {
	switch s {
	case "critical":
		return "critical"
	case "high":
		return "error"
	case "medium":
		return "warning"
	default:
		return "info"
	}
}
