// Package service — IngestService composes scan result writing and score recomputation.
package service

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/kosamrv-ux/vendorshield/internal/domain"
)

// ScanResultWriter is the subset of score repository needed for ingest.
type ScanResultWriter interface {
	WriteScanResult(ctx context.Context, sr domain.ScanResult) error
}

// IngestService handles writing scan results and triggering score recomputation.
type IngestService struct {
	scanWriter  ScanResultWriter
	scoreSvc    *ScoreService
	alertSvc    *AlertService
	vendorRepo  VendorRepo
	log         *zap.Logger
}

// NewIngestService creates a new IngestService.
func NewIngestService(
	sw ScanResultWriter,
	scoreSvc *ScoreService,
	alertSvc *AlertService,
	vendorRepo VendorRepo,
	log *zap.Logger,
) *IngestService {
	return &IngestService{
		scanWriter: sw,
		scoreSvc:   scoreSvc,
		alertSvc:   alertSvc,
		vendorRepo: vendorRepo,
		log:        log,
	}
}

// WriteScanResult persists a scan result from a crawler.
func (s *IngestService) WriteScanResult(ctx context.Context, sr domain.ScanResult) error {
	if err := s.scanWriter.WriteScanResult(ctx, sr); err != nil {
		return fmt.Errorf("IngestService.WriteScanResult: %w", err)
	}

	return nil
}

// ComputeAndSave recomputes the risk score for a vendor and triggers alert evaluation.
func (s *IngestService) ComputeAndSave(ctx context.Context, vendorID uuid.UUID) (*domain.RiskScore, error) {
	score, err := s.scoreSvc.ComputeAndSave(ctx, vendorID)
	if err != nil {
		return nil, fmt.Errorf("IngestService.ComputeAndSave score: %w", err)
	}

	// Evaluate alert policies asynchronously — don't block the ingest response
	go func() {
		if alertErr := s.alertSvc.EvaluatePoliciesForVendor(ctx, vendorID, score); alertErr != nil {
			s.log.Warn("alert policy evaluation failed after ingest",
				zap.Error(alertErr),
				zap.String("vendor_id", vendorID.String()),
			)
		}
	}()

	return score, nil
}
