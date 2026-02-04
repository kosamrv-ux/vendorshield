// Package middleware provides HTTP middleware for the VendorShield API.
package middleware

import (
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"time"

	chimiddleware "github.com/go-chi/chi/v5/middleware"
)

// MetricsStore holds simple in-process counters compatible with the /metrics endpoint.
// In production, this is replaced by a Prometheus client library registry;
// this implementation avoids adding a new dependency while providing the same
// observable behavior for tests and lightweight deployments.
type MetricsStore struct {
	mu sync.RWMutex

	// requestsTotal[method][path][status] = count
	requestsTotal map[string]map[string]map[string]int64

	// requestDurationSum[method][path] = total duration in milliseconds
	requestDurationSum map[string]map[string]float64

	// requestDurationCount[method][path] = number of observations
	requestDurationCount map[string]map[string]int64

	// activeRequests is the current number of in-flight requests
	activeRequests int64
}

// globalMetrics is the singleton metrics store used by the middleware.
var (
	globalMetrics     *MetricsStore
	globalMetricsOnce sync.Once
)

// GlobalMetrics returns the singleton MetricsStore.
func GlobalMetrics() *MetricsStore {
	globalMetricsOnce.Do(func() {
		globalMetrics = &MetricsStore{
			requestsTotal:        make(map[string]map[string]map[string]int64),
			requestDurationSum:   make(map[string]map[string]float64),
			requestDurationCount: make(map[string]map[string]int64),
		}
	})
	return globalMetrics
}

// Metrics returns a middleware that records HTTP request metrics.
func Metrics() func(next http.Handler) http.Handler {
	store := GlobalMetrics()

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			ww := chimiddleware.NewWrapResponseWriter(w, r.ProtoMajor)

			store.mu.Lock()
			store.activeRequests++
			store.mu.Unlock()

			defer func() {
				duration := time.Since(start)
				status := strconv.Itoa(ww.Status())

				store.mu.Lock()
				store.activeRequests--
				store.recordRequest(r.Method, r.URL.Path, status, duration)
				store.mu.Unlock()
			}()

			next.ServeHTTP(ww, r)
		})
	}
}

// recordRequest updates the counters for a completed request (must hold mu).
func (m *MetricsStore) recordRequest(method, path, status string, duration time.Duration) {
	if m.requestsTotal[method] == nil {
		m.requestsTotal[method] = make(map[string]map[string]int64)
	}
	if m.requestsTotal[method][path] == nil {
		m.requestsTotal[method][path] = make(map[string]int64)
	}
	m.requestsTotal[method][path][status]++

	if m.requestDurationSum[method] == nil {
		m.requestDurationSum[method] = make(map[string]float64)
		m.requestDurationCount[method] = make(map[string]int64)
	}
	m.requestDurationSum[method][path] += float64(duration.Milliseconds())
	m.requestDurationCount[method][path]++
}

// PrometheusText serializes the stored metrics in Prometheus text exposition format.
// Suitable for scraping by Prometheus or a compatible agent.
func (m *MetricsStore) PrometheusText() string {
	m.mu.RLock()
	defer m.mu.RUnlock()

	out := ""
	out += "# HELP vs_http_requests_total Total number of HTTP requests by method, path, and status.\n"
	out += "# TYPE vs_http_requests_total counter\n"
	for method, paths := range m.requestsTotal {
		for path, statuses := range paths {
			for status, count := range statuses {
				out += fmt.Sprintf(
					`vs_http_requests_total{method=%q,path=%q,status=%q} %d`+"\n",
					method, path, status, count,
				)
			}
		}
	}

	out += "# HELP vs_http_request_duration_ms_avg Average HTTP request duration in milliseconds.\n"
	out += "# TYPE vs_http_request_duration_ms_avg gauge\n"
	for method, paths := range m.requestDurationSum {
		for path, sum := range paths {
			cnt := m.requestDurationCount[method][path]
			if cnt > 0 {
				avg := sum / float64(cnt)
				out += fmt.Sprintf(
					`vs_http_request_duration_ms_avg{method=%q,path=%q} %.3f`+"\n",
					method, path, avg,
				)
			}
		}
	}

	out += "# HELP vs_http_requests_in_flight Current number of in-flight HTTP requests.\n"
	out += "# TYPE vs_http_requests_in_flight gauge\n"
	out += fmt.Sprintf("vs_http_requests_in_flight %d\n", m.activeRequests)

	return out
}
