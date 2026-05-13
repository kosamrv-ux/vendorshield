// Package worker — webhook_worker.go runs the webhook delivery background job.
// It polls the webhook_deliveries outbox table and processes pending deliveries
// with exponential backoff.
package worker

import (
	"context"
	"time"

	"go.uber.org/zap"
)

// WebhookDeliveryWorker polls and delivers pending webhook payloads.
type WebhookDeliveryWorker struct {
	service  webhookDeliverySvc
	interval time.Duration
	batch    int
	log      *zap.Logger
}

type webhookDeliverySvc interface {
	DeliverPending(ctx context.Context, batchSize int) error
}

// NewWebhookDeliveryWorker creates a WebhookDeliveryWorker.
func NewWebhookDeliveryWorker(svc webhookDeliverySvc, log *zap.Logger) *WebhookDeliveryWorker {
	return &WebhookDeliveryWorker{
		service:  svc,
		interval: 10 * time.Second,
		batch:    50,
		log:      log,
	}
}

// Run starts the worker loop. Blocks until ctx is cancelled.
func (w *WebhookDeliveryWorker) Run(ctx context.Context) {
	w.log.Info("webhook delivery worker started", zap.Duration("interval", w.interval))
	ticker := time.NewTicker(w.interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			w.log.Info("webhook delivery worker stopped")
			return
		case <-ticker.C:
			if err := w.service.DeliverPending(ctx, w.batch); err != nil {
				w.log.Error("webhook delivery batch failed", zap.Error(err))
			}
		}
	}
}
