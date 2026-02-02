package worker

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"
)

// mockScoreComputeService records calls to ComputeAndSave.
type mockScoreComputeService struct {
	called    []uuid.UUID
	returnErr error
}

func (m *mockScoreComputeService) ComputeAndSave(_ context.Context, vendorID uuid.UUID) error {
	m.called = append(m.called, vendorID)
	return m.returnErr
}

func noopWorkerLogger() *zap.Logger {
	return zap.NewNop()
}

func TestProcessJob_ValidPayload(t *testing.T) {
	mock := &mockScoreComputeService{}
	w := &ScoreWorker{scoreSvc: mock, log: noopWorkerLogger()}

	vendorID := uuid.New()
	job := ScoreRecomputeJob{
		VendorID:   vendorID.String(),
		Reason:     "ingest",
		EnqueuedAt: time.Now().UTC(),
	}

	if err := w.processJob(context.Background(), job); err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}

	if len(mock.called) != 1 {
		t.Fatalf("expected ComputeAndSave called once, got %d", len(mock.called))
	}
	if mock.called[0] != vendorID {
		t.Errorf("expected vendor %s, got %s", vendorID, mock.called[0])
	}
}

func TestProcessJob_InvalidVendorID(t *testing.T) {
	mock := &mockScoreComputeService{}
	w := &ScoreWorker{scoreSvc: mock, log: noopWorkerLogger()}

	job := ScoreRecomputeJob{
		VendorID:   "not-a-uuid",
		Reason:     "ingest",
		EnqueuedAt: time.Now().UTC(),
	}

	if err := w.processJob(context.Background(), job); err == nil {
		t.Error("expected error for invalid vendor ID, got nil")
	}
	if len(mock.called) != 0 {
		t.Errorf("expected ComputeAndSave not called, but was called %d times", len(mock.called))
	}
}

func TestEnqueueScoreRecompute_PayloadRoundTrip(t *testing.T) {
	vendorID := uuid.New()
	job := ScoreRecomputeJob{
		VendorID:   vendorID.String(),
		Reason:     "manual",
		EnqueuedAt: time.Now().UTC().Truncate(time.Second),
	}

	payload, err := json.Marshal(job)
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}

	var decoded ScoreRecomputeJob
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}

	if decoded.VendorID != job.VendorID {
		t.Errorf("vendor_id mismatch: got %q, want %q", decoded.VendorID, job.VendorID)
	}
	if decoded.Reason != job.Reason {
		t.Errorf("reason mismatch: got %q, want %q", decoded.Reason, job.Reason)
	}
}

func TestProcessJob_ServiceError_IsReturned(t *testing.T) {
	errServiceFailure := errors.New("score service unavailable")
	mock := &mockScoreComputeService{returnErr: errServiceFailure}
	w := &ScoreWorker{scoreSvc: mock, log: noopWorkerLogger()}

	vendorID := uuid.New()
	job := ScoreRecomputeJob{
		VendorID:   vendorID.String(),
		Reason:     "scheduled",
		EnqueuedAt: time.Now().UTC(),
	}

	if err := w.processJob(context.Background(), job); err == nil {
		t.Error("expected error when service fails, got nil")
	}
}
