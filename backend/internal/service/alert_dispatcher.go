// Package service — AlertDispatcher routes alert notifications to one or more
// delivery channels (Slack, PagerDuty, email). Previously the alert_dispatcher
// contained delivery-specific code inline; this refactor introduces a Channel
// interface that each delivery mechanism implements, making it trivial to add
// new channels without modifying the dispatch logic.
package service

import (
	"context"
	"fmt"
	"sync"
	"time"

	"go.uber.org/zap"

	"github.com/kosamrv-ux/vendorshield/internal/domain"
)

// Channel is the interface that all alert delivery mechanisms implement.
// Implementations: SlackChannel, PagerDutyChannel, EmailChannel (SES).
type Channel interface {
	// Name returns the human-readable name for logging and monitoring.
	Name() string

	// Deliver sends an alert notification.
	// Returns an error if delivery fails; the dispatcher retries on error.
	Deliver(ctx context.Context, alert domain.Alert, vendor domain.Vendor) error
}

// DispatchConfig controls dispatcher behaviour.
type DispatchConfig struct {
	// MaxRetries is the number of delivery attempts per channel per alert.
	MaxRetries int

	// RetryDelay is the wait between retry attempts.
	RetryDelay time.Duration

	// Parallel enables concurrent delivery to all channels simultaneously.
	// When false, channels are tried in registration order (useful for testing).
	Parallel bool
}

// DefaultDispatchConfig returns production-appropriate defaults.
func DefaultDispatchConfig() DispatchConfig {
	return DispatchConfig{
		MaxRetries: 3,
		RetryDelay: 5 * time.Second,
		Parallel:   true,
	}
}

// AlertDispatcher delivers alert notifications to registered channels.
// It is safe for concurrent use. Channel registration is done at startup
// (not thread-safe during registration; use before serving requests).
type AlertDispatcher struct {
	channels []Channel
	cfg      DispatchConfig
	log      *zap.Logger
}

// NewAlertDispatcher creates a new AlertDispatcher.
func NewAlertDispatcher(cfg DispatchConfig, log *zap.Logger) *AlertDispatcher {
	return &AlertDispatcher{cfg: cfg, log: log}
}

// Register adds a delivery channel. Must be called before Dispatch.
func (d *AlertDispatcher) Register(ch Channel) {
	d.channels = append(d.channels, ch)
	d.log.Info("alert channel registered", zap.String("channel", ch.Name()))
}

// Dispatch delivers an alert to all registered channels.
// If Parallel is set, all channels are tried concurrently.
// Errors from individual channels are logged but do not stop delivery to
// other channels — a Slack failure should not prevent PagerDuty delivery.
func (d *AlertDispatcher) Dispatch(ctx context.Context, alert domain.Alert, vendor domain.Vendor) {
	if len(d.channels) == 0 {
		d.log.Warn("alert dispatcher has no channels registered",
			zap.String("alert_id", alert.ID.String()))
		return
	}

	if d.cfg.Parallel {
		d.dispatchParallel(ctx, alert, vendor)
	} else {
		d.dispatchSerial(ctx, alert, vendor)
	}
}

// dispatchParallel fans out to all channels concurrently.
func (d *AlertDispatcher) dispatchParallel(ctx context.Context, alert domain.Alert, vendor domain.Vendor) {
	var wg sync.WaitGroup
	for _, ch := range d.channels {
		wg.Add(1)
		go func(ch Channel) {
			defer wg.Done()
			d.deliverWithRetry(ctx, ch, alert, vendor)
		}(ch)
	}
	wg.Wait()
}

// dispatchSerial delivers to channels one at a time (used in tests).
func (d *AlertDispatcher) dispatchSerial(ctx context.Context, alert domain.Alert, vendor domain.Vendor) {
	for _, ch := range d.channels {
		d.deliverWithRetry(ctx, ch, alert, vendor)
	}
}

// deliverWithRetry attempts delivery to a single channel with exponential backoff.
func (d *AlertDispatcher) deliverWithRetry(
	ctx context.Context,
	ch Channel,
	alert domain.Alert,
	vendor domain.Vendor,
) {
	var lastErr error
	for attempt := 1; attempt <= d.cfg.MaxRetries; attempt++ {
		if ctx.Err() != nil {
			d.log.Warn("alert dispatch cancelled",
				zap.String("channel", ch.Name()),
				zap.String("alert_id", alert.ID.String()),
			)
			return
		}

		if err := ch.Deliver(ctx, alert, vendor); err != nil {
			lastErr = err
			d.log.Warn("alert delivery failed, will retry",
				zap.String("channel", ch.Name()),
				zap.String("alert_id", alert.ID.String()),
				zap.Int("attempt", attempt),
				zap.Int("max_retries", d.cfg.MaxRetries),
				zap.Error(err),
			)

			if attempt < d.cfg.MaxRetries {
				delay := d.cfg.RetryDelay * time.Duration(attempt) // linear backoff
				select {
				case <-ctx.Done():
					return
				case <-time.After(delay):
				}
			}
			continue
		}

		d.log.Info("alert delivered",
			zap.String("channel", ch.Name()),
			zap.String("alert_id", alert.ID.String()),
			zap.Int("attempt", attempt),
		)
		return
	}

	d.log.Error("alert delivery failed after all retries",
		zap.String("channel", ch.Name()),
		zap.String("alert_id", alert.ID.String()),
		zap.Int("retries", d.cfg.MaxRetries),
		zap.Error(lastErr),
	)
}

// ChannelStats tracks per-channel delivery metrics.
type ChannelStats struct {
	Name        string
	Delivered   int64
	Failed      int64
	LastSuccess time.Time
	LastError   error
}

// ── Built-in no-op channel for development/testing ────────────────────────────

// LogChannel is a Channel implementation that logs alerts instead of delivering them.
// Useful in development and as a fallback when no channels are configured.
type LogChannel struct {
	log *zap.Logger
}

// NewLogChannel creates a LogChannel.
func NewLogChannel(log *zap.Logger) *LogChannel {
	return &LogChannel{log: log}
}

// Name implements Channel.
func (c *LogChannel) Name() string { return "log" }

// Deliver logs the alert details.
func (c *LogChannel) Deliver(_ context.Context, alert domain.Alert, vendor domain.Vendor) error {
	c.log.Info("alert notification (log channel)",
		zap.String("alert_id", alert.ID.String()),
		zap.String("vendor_name", vendor.Name),
		zap.String("vendor_id", vendor.ID.String()),
		zap.Float64("score", func() float64 {
			if alert.CurrentScore != nil {
				return *alert.CurrentScore
			}
			return 0
		}()),
	)
	return nil
}

// Ensure compile-time interface compliance.
var _ Channel = (*LogChannel)(nil)
var _ fmt.Stringer = (*ChannelStats)(nil)

func (s *ChannelStats) String() string {
	return fmt.Sprintf("channel=%s delivered=%d failed=%d", s.Name, s.Delivered, s.Failed)
}
