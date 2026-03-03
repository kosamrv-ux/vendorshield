// Package worker contains background job processors for VendorShield.
// This file implements a bounded goroutine pool with configurable concurrency,
// retry-with-backoff, and dead-letter queue (DLQ) support.
package worker

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"
)

const (
	// DLQSuffix is appended to any queue name to derive its dead-letter queue key.
	// e.g. vs:queue:score_recompute → vs:queue:score_recompute:dlq
	DLQSuffix = ":dlq"

	// DefaultMaxRetries is the number of times a job is retried before DLQ.
	DefaultMaxRetries = 3

	// DefaultBaseDelay is the initial retry backoff delay (doubles each attempt).
	DefaultBaseDelay = 2 * time.Second

	// DefaultWorkerConcurrency is the number of goroutines the pool spawns.
	DefaultWorkerConcurrency = 5

	// DefaultPollTimeout is how long BLPop waits before returning empty.
	DefaultPollTimeout = 500 * time.Millisecond
)

// JobEnvelope wraps a raw job payload with retry metadata.
// This is the structure stored in both the main queue and the DLQ.
type JobEnvelope struct {
	Payload     json.RawMessage `json:"payload"`
	Attempts    int             `json:"attempts"`
	LastError   string          `json:"last_error,omitempty"`
	EnqueuedAt  time.Time       `json:"enqueued_at"`
	NextAttempt time.Time       `json:"next_attempt"`
}

// JobHandler is the function signature that a consumer must implement.
type JobHandler func(ctx context.Context, payload json.RawMessage) error

// WorkerPoolConfig holds configuration for a WorkerPool.
type WorkerPoolConfig struct {
	// QueueKey is the Redis list key to consume from.
	QueueKey string

	// Concurrency is the number of parallel job processors.
	// Default: DefaultWorkerConcurrency.
	Concurrency int

	// MaxRetries is the maximum number of delivery attempts before DLQ.
	// Default: DefaultMaxRetries.
	MaxRetries int

	// BaseDelay is the initial retry backoff. Each retry doubles the delay.
	// Default: DefaultBaseDelay.
	BaseDelay time.Duration

	// PollTimeout is how long BLPop waits on an empty queue.
	PollTimeout time.Duration
}

// WithDefaults returns a copy of the config with zero-value fields filled in.
func (c WorkerPoolConfig) WithDefaults() WorkerPoolConfig {
	if c.Concurrency <= 0 {
		c.Concurrency = DefaultWorkerConcurrency
	}
	if c.MaxRetries <= 0 {
		c.MaxRetries = DefaultMaxRetries
	}
	if c.BaseDelay <= 0 {
		c.BaseDelay = DefaultBaseDelay
	}
	if c.PollTimeout <= 0 {
		c.PollTimeout = DefaultPollTimeout
	}
	return c
}

// WorkerPool processes jobs from a Redis list with bounded concurrency,
// retry-with-exponential-backoff, and a dead-letter queue for unrecoverable jobs.
type WorkerPool struct {
	redis   *redis.Client
	handler JobHandler
	cfg     WorkerPoolConfig
	dlqKey  string
	log     *zap.Logger
}

// NewWorkerPool creates a new WorkerPool.
func NewWorkerPool(
	client *redis.Client,
	handler JobHandler,
	cfg WorkerPoolConfig,
	log *zap.Logger,
) *WorkerPool {
	cfg = cfg.WithDefaults()
	return &WorkerPool{
		redis:   client,
		handler: handler,
		cfg:     cfg,
		dlqKey:  cfg.QueueKey + DLQSuffix,
		log:     log,
	}
}

// Run starts the worker pool and blocks until ctx is cancelled.
// It spawns cfg.Concurrency goroutines and waits for all to exit cleanly.
func (p *WorkerPool) Run(ctx context.Context) {
	p.log.Info("worker pool starting",
		zap.String("queue", p.cfg.QueueKey),
		zap.Int("concurrency", p.cfg.Concurrency),
		zap.Int("max_retries", p.cfg.MaxRetries),
	)

	var wg sync.WaitGroup
	for i := 0; i < p.cfg.Concurrency; i++ {
		wg.Add(1)
		go func(workerID int) {
			defer wg.Done()
			p.loop(ctx, workerID)
		}(i)
	}

	wg.Wait()
	p.log.Info("worker pool stopped", zap.String("queue", p.cfg.QueueKey))
}

// loop is the inner consumer loop for a single worker goroutine.
func (p *WorkerPool) loop(ctx context.Context, workerID int) {
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		result, err := p.redis.BLPop(ctx, p.cfg.PollTimeout, p.cfg.QueueKey).Result()
		if err != nil {
			if err == redis.Nil || err == context.Canceled || err == context.DeadlineExceeded {
				continue
			}
			p.log.Error("worker BLPop error",
				zap.Int("worker_id", workerID),
				zap.String("queue", p.cfg.QueueKey),
				zap.Error(err),
			)
			continue
		}

		if len(result) < 2 {
			continue
		}

		var env JobEnvelope
		if err := json.Unmarshal([]byte(result[1]), &env); err != nil {
			// Cannot deserialize — send to DLQ immediately.
			p.sendToDLQ(ctx, result[1], "unmarshal failed: "+err.Error())
			continue
		}

		env.Attempts++
		lag := time.Since(env.EnqueuedAt)
		p.log.Debug("processing job",
			zap.Int("worker_id", workerID),
			zap.Int("attempt", env.Attempts),
			zap.Duration("queue_lag", lag),
		)

		if err := p.handler(ctx, env.Payload); err != nil {
			p.log.Warn("job failed",
				zap.Int("worker_id", workerID),
				zap.Int("attempt", env.Attempts),
				zap.Error(err),
			)

			if env.Attempts >= p.cfg.MaxRetries {
				env.LastError = err.Error()
				p.sendEnvelopeToDLQ(ctx, env)
			} else {
				// Exponential backoff: requeue after delay.
				delay := backoffDelay(p.cfg.BaseDelay, env.Attempts)
				env.LastError = err.Error()
				env.NextAttempt = time.Now().Add(delay)
				p.requeueWithDelay(ctx, env, delay)
			}
			continue
		}

		p.log.Debug("job succeeded",
			zap.Int("worker_id", workerID),
			zap.Duration("queue_lag", lag),
		)
	}
}

// sendToDLQ sends a raw string payload to the dead-letter queue.
func (p *WorkerPool) sendToDLQ(ctx context.Context, raw, reason string) {
	env := JobEnvelope{
		Payload:    json.RawMessage(raw),
		Attempts:   1,
		LastError:  reason,
		EnqueuedAt: time.Now().UTC(),
	}
	p.sendEnvelopeToDLQ(ctx, env)
}

// sendEnvelopeToDLQ writes a job envelope to the dead-letter queue.
func (p *WorkerPool) sendEnvelopeToDLQ(ctx context.Context, env JobEnvelope) {
	data, _ := json.Marshal(env)
	if err := p.redis.RPush(ctx, p.dlqKey, data).Err(); err != nil {
		p.log.Error("failed to write to DLQ",
			zap.String("dlq", p.dlqKey),
			zap.Error(err),
		)
		return
	}
	p.log.Warn("job moved to DLQ",
		zap.String("dlq", p.dlqKey),
		zap.Int("attempts", env.Attempts),
		zap.String("last_error", env.LastError),
	)
}

// requeueWithDelay re-pushes the envelope after sleeping for the backoff duration.
// In production a sorted-set-based delay queue would be more precise, but for
// sub-minute delays a sleep + requeue is simpler and sufficient.
func (p *WorkerPool) requeueWithDelay(ctx context.Context, env JobEnvelope, delay time.Duration) {
	go func() {
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
		data, _ := json.Marshal(env)
		if err := p.redis.RPush(ctx, p.cfg.QueueKey, data).Err(); err != nil {
			p.log.Error("failed to requeue job after backoff",
				zap.String("queue", p.cfg.QueueKey),
				zap.Error(err),
			)
		}
	}()
}

// backoffDelay computes the exponential backoff for attempt n (1-indexed).
// delay = base * 2^(n-1), capped at 5 minutes.
func backoffDelay(base time.Duration, attempt int) time.Duration {
	factor := math.Pow(2, float64(attempt-1))
	delay := time.Duration(float64(base) * factor)
	max := 5 * time.Minute
	if delay > max {
		return max
	}
	return delay
}

// Enqueue pushes a new job payload onto the specified queue wrapped in a JobEnvelope.
func Enqueue(ctx context.Context, client *redis.Client, queueKey string, payload interface{}) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("Enqueue marshal payload: %w", err)
	}

	env := JobEnvelope{
		Payload:    raw,
		Attempts:   0,
		EnqueuedAt: time.Now().UTC(),
	}

	data, err := json.Marshal(env)
	if err != nil {
		return fmt.Errorf("Enqueue marshal envelope: %w", err)
	}

	return client.RPush(ctx, queueKey, data).Err()
}
