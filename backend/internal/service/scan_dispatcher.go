// Package service — ScanDispatcher routes incoming scan results from the
// ingest endpoint to the appropriate handler based on crawler_type.
// Previously the ingest handler contained a switch statement with all the
// routing logic. Extracting this to a service makes it testable and allows
// adding new crawler types without modifying the HTTP layer.
package service

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"github.com/kosamrv-ux/vendorshield/internal/domain"
)

// CrawlerType constants define the supported crawler types.
// Adding a new crawler requires: (1) new const here, (2) new handler method,
// (3) Lambda function, (4) EventBridge schedule.
const (
	CrawlerTypeNVD    = "nvd"
	CrawlerTypeSSL    = "ssl"
	CrawlerTypeDNS    = "dns"
	CrawlerTypeBreach = "breach"
)

// ScanHandler is the interface that each crawler-specific handler implements.
type ScanHandler interface {
	Handle(ctx context.Context, vendorID uuid.UUID, data []byte) error
}

// ScanDispatcher routes scan result payloads to the correct handler
// based on the crawler_type field in the ingest payload.
type ScanDispatcher struct {
	handlers map[string]ScanHandler
	log      *zap.Logger
}

// NewScanDispatcher creates a dispatcher with registered handlers.
// All supported crawlerType values must be registered; unregistered types
// are rejected at dispatch time.
func NewScanDispatcher(handlers map[string]ScanHandler, log *zap.Logger) *ScanDispatcher {
	return &ScanDispatcher{handlers: handlers, log: log}
}

// Dispatch routes a scan result to the appropriate handler.
// Returns an error if the crawler type is not registered or the handler fails.
func (d *ScanDispatcher) Dispatch(ctx context.Context, sr domain.ScanResult) error {
	handler, ok := d.handlers[sr.CrawlerType]
	if !ok {
		return fmt.Errorf("ScanDispatcher: no handler registered for crawler_type %q", sr.CrawlerType)
	}

	d.log.Debug("dispatching scan result",
		zap.String("crawler_type", sr.CrawlerType),
		zap.String("vendor_id", sr.VendorID.String()),
		zap.String("scan_id", sr.ScanID.String()),
	)

	if err := handler.Handle(ctx, sr.VendorID, []byte(sr.DataJSON)); err != nil {
		return fmt.Errorf("ScanDispatcher: handler %q: %w", sr.CrawlerType, err)
	}

	return nil
}

// RegisteredCrawlerTypes returns the list of crawler types with registered handlers.
func (d *ScanDispatcher) RegisteredCrawlerTypes() []string {
	types := make([]string, 0, len(d.handlers))
	for t := range d.handlers {
		types = append(types, t)
	}
	return types
}

// NoopScanHandler is a placeholder handler used during testing.
type NoopScanHandler struct {
	CallCount int
}

// Handle records the call and does nothing else.
func (n *NoopScanHandler) Handle(_ context.Context, _ uuid.UUID, _ []byte) error {
	n.CallCount++
	return nil
}
