package observability

import (
	"fmt"
	"sync"
)

// BusinessMetrics records domain-specific counters and gauges that are
// scraped by the /metrics endpoint alongside the HTTP request metrics.
//
// This avoids importing the full Prometheus client as a direct dependency.
// Production deployments can swap this for the real prometheus/client_golang
// library by wrapping these methods to delegate to a prometheus.Registry.
type BusinessMetrics struct {
	mu sync.RWMutex

	// vendorRiskLevels is a gauge set: risk_level → count of vendors
	vendorRiskLevels map[string]int64

	// activeAlerts is a gauge set: severity → count of open alerts
	activeAlerts map[string]int64

	// scoreComputeTotal is a counter: reason → count of score computations
	scoreComputeTotal map[string]int64

	// ingestTotal is a counter: crawler_type → ingest event count
	ingestTotal map[string]int64

	// scoreQueueDepth is a gauge for the Redis recompute queue length
	scoreQueueDepth int64
}

var (
	globalBizMetrics     *BusinessMetrics
	globalBizMetricsOnce sync.Once
)

// GlobalBusinessMetrics returns the singleton BusinessMetrics.
func GlobalBusinessMetrics() *BusinessMetrics {
	globalBizMetricsOnce.Do(func() {
		globalBizMetrics = &BusinessMetrics{
			vendorRiskLevels:  make(map[string]int64),
			activeAlerts:      make(map[string]int64),
			scoreComputeTotal: make(map[string]int64),
			ingestTotal:       make(map[string]int64),
		}
	})
	return globalBizMetrics
}

// SetVendorRiskLevel updates the gauge for a given risk level.
func (m *BusinessMetrics) SetVendorRiskLevel(level string, count int64) {
	m.mu.Lock()
	m.vendorRiskLevels[level] = count
	m.mu.Unlock()
}

// SetActiveAlerts updates the open alert count for a severity.
func (m *BusinessMetrics) SetActiveAlerts(severity string, count int64) {
	m.mu.Lock()
	m.activeAlerts[severity] = count
	m.mu.Unlock()
}

// IncScoreCompute increments the score computation counter for a reason.
func (m *BusinessMetrics) IncScoreCompute(reason string) {
	m.mu.Lock()
	m.scoreComputeTotal[reason]++
	m.mu.Unlock()
}

// IncIngest increments the ingest counter for a crawler type.
func (m *BusinessMetrics) IncIngest(crawlerType string) {
	m.mu.Lock()
	m.ingestTotal[crawlerType]++
	m.mu.Unlock()
}

// SetScoreQueueDepth sets the current score recomputation queue depth.
func (m *BusinessMetrics) SetScoreQueueDepth(depth int64) {
	m.mu.Lock()
	m.scoreQueueDepth = depth
	m.mu.Unlock()
}

// PrometheusText renders the business metrics in Prometheus text format.
func (m *BusinessMetrics) PrometheusText() string {
	m.mu.RLock()
	defer m.mu.RUnlock()

	out := ""

	out += "# HELP vs_vendors_by_risk_level Number of vendors by current risk level.\n"
	out += "# TYPE vs_vendors_by_risk_level gauge\n"
	for level, count := range m.vendorRiskLevels {
		out += fmt.Sprintf(`vs_vendors_by_risk_level{level=%q} %d`+"\n", level, count)
	}

	out += "# HELP vs_active_alerts_total Number of open alerts by severity.\n"
	out += "# TYPE vs_active_alerts_total gauge\n"
	for sev, count := range m.activeAlerts {
		out += fmt.Sprintf(`vs_active_alerts_total{severity=%q} %d`+"\n", sev, count)
	}

	out += "# HELP vs_score_computations_total Total number of score computations.\n"
	out += "# TYPE vs_score_computations_total counter\n"
	for reason, count := range m.scoreComputeTotal {
		out += fmt.Sprintf(`vs_score_computations_total{reason=%q} %d`+"\n", reason, count)
	}

	out += "# HELP vs_ingest_events_total Total number of crawler ingest events.\n"
	out += "# TYPE vs_ingest_events_total counter\n"
	for ct, count := range m.ingestTotal {
		out += fmt.Sprintf(`vs_ingest_events_total{crawler_type=%q} %d`+"\n", ct, count)
	}

	out += "# HELP vs_score_queue_depth Current number of score recompute jobs queued.\n"
	out += "# TYPE vs_score_queue_depth gauge\n"
	out += fmt.Sprintf("vs_score_queue_depth %d\n", m.scoreQueueDepth)

	return out
}
