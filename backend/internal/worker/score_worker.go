// Package worker contains background job processors for VendorShield.
package worker

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"
)

const (
	// ScoreRecomputeQueue is the Redis list key for pending score recomputation jobs.
	ScoreRecomputeQueue = "vs:queue:score_recompute"

	// scoreWorkerBatchSize is the number of jobs processed per poll cycle.
	scoreWorkerBatchSize = 10

	// scoreWorkerPollInterval is how often the worker checks for new jobs when idle.
	scoreWorkerPollInterval = 5 * time.Second

	// scoreWorkerJobTTL is the maximum time a single job may run.
	scoreWorkerJobTTL = 30 * time.Second
)

// ScoreRecomputeJob is the job payload for score recomputation.
type ScoreRecomputeJob struct {
	VendorID  string    `json:"vendor_id"`
	Reason    string    `json:"reason"` // "ingest" | "scheduled" | "manual"
	EnqueuedAt time.Time `json:"enqueued_at"`
}

// ScoreComputeService is the subset of ScoreService needed by the worker.
type ScoreComputeService interface {
	ComputeAndSave(ctx context.Context, vendorID uuid.UUID) error
}

// ScoreWorker processes score recomputation jobs from the Redis queue.
type ScoreWorker struct {
	queue    *redis.Client
	scoreSvc ScoreComputeService
	log      *zap.Logger
}

// NewScoreWorker creates a new ScoreWorker.
func NewScoreWorker(queue *redis.Client, scoreSvc ScoreComputeService, log *zap.Logger) *ScoreWorker {
	return &ScoreWorker{
		queue:    queue,
		scoreSvc: scoreSvc,
		log:      log,
	}
}

// Run starts the worker loop. It blocks until ctx is cancelled.
func (w *ScoreWorker) Run(ctx context.Context) {
	w.log.Info("score worker started")

	for {
		select {
		case <-ctx.Done():
			w.log.Info("score worker stopping")
			return
		default:
		}

		processed := w.processBatch(ctx)
		if processed == 0 {
			// Nothing to do — back off to avoid tight-looping
			select {
			case <-ctx.Done():
				return
			case <-time.After(scoreWorkerPollInterval):
			}
		}
	}
}

// processBatch pops up to scoreWorkerBatchSize jobs from the queue and processes them.
// Returns the number of jobs processed.
func (w *ScoreWorker) processBatch(ctx context.Context) int {
	processed := 0

	for range scoreWorkerBatchSize {
		// BLPOP with a short timeout so we don't block the ctx.Done check
		result, err := w.queue.BLPop(ctx, 100*time.Millisecond, ScoreRecomputeQueue).Result()
		if err != nil {
			if err == redis.Nil {
				break
			}
			w.log.Error("score worker: BLPOP failed", zap.Error(err))
			break
		}

		if len(result) < 2 {
			continue
		}

		var job ScoreRecomputeJob
		if err := json.Unmarshal([]byte(result[1]), &job); err != nil {
			w.log.Error("score worker: malformed job payload", zap.Error(err), zap.String("raw", result[1]))
			continue
		}

		if err := w.processJob(ctx, job); err != nil {
			w.log.Error("score worker: job failed",
				zap.Error(err),
				zap.String("vendor_id", job.VendorID),
				zap.String("reason", job.Reason),
			)
		}

		processed++
	}

	return processed
}

// processJob executes a single score recompute job.
func (w *ScoreWorker) processJob(ctx context.Context, job ScoreRecomputeJob) error {
	vendorID, err := uuid.Parse(job.VendorID)
	if err != nil {
		return fmt.Errorf("invalid vendor_id %q: %w", job.VendorID, err)
	}

	jobCtx, cancel := context.WithTimeout(ctx, scoreWorkerJobTTL)
	defer cancel()

	lag := time.Since(job.EnqueuedAt)
	w.log.Info("processing score recompute job",
		zap.String("vendor_id", job.VendorID),
		zap.String("reason", job.Reason),
		zap.Duration("queue_lag", lag),
	)

	if err := w.scoreSvc.ComputeAndSave(jobCtx, vendorID); err != nil {
		return fmt.Errorf("ComputeAndSave: %w", err)
	}

	return nil
}

// EnqueueScoreRecompute adds a recomputation job to the Redis queue.
// This is called from the ingest handler after receiving new scan data.
func EnqueueScoreRecompute(ctx context.Context, queue *redis.Client, vendorID uuid.UUID, reason string) error {
	job := ScoreRecomputeJob{
		VendorID:   vendorID.String(),
		Reason:     reason,
		EnqueuedAt: time.Now().UTC(),
	}

	payload, err := json.Marshal(job)
	if err != nil {
		return fmt.Errorf("EnqueueScoreRecompute marshal: %w", err)
	}

	return queue.RPush(ctx, ScoreRecomputeQueue, payload).Err()
}
