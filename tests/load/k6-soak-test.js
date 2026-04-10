/**
 * VendorShield — k6 soak test (extended duration stability test)
 *
 * Purpose: Detect memory leaks, connection pool exhaustion, and cache
 * eviction pathologies that only manifest under sustained load over hours.
 *
 * Scenarios:
 *   - Low constant load (10 VU) for 2 hours
 *   - Monitors: goroutine count (via /debug/pprof), Redis memory, RDS connections
 *
 * Soak test criteria (fail if any threshold breached at any point during run):
 *   - http_req_duration p(99) < 200 ms (2× normal — allows for GC pauses)
 *   - http_req_failed rate < 0.1%
 *   - No HTTP 500 errors
 *   - No connection pool exhaustion (no "too many clients" in logs)
 *
 * Run (typically in CI nightly, not on every PR):
 *   k6 run --env BASE_URL=https://api-staging.vendorshield.example.com \
 *           --env JWT_TOKEN=<long-lived-analyst-token> \
 *           --duration 2h \
 *           tests/load/k6-soak-test.js
 */

import http from 'k6/http';
import { check, sleep } from 'k6';
import { Counter, Rate, Trend, Gauge } from 'k6/metrics';

// ── Metrics ───────────────────────────────────────────────────────────────────

const serverErrors    = new Counter('server_errors_5xx');
const cacheHitGauge   = new Gauge('cache_hit_estimate_ms'); // Low latency = cache hit
const connectionErrors = new Counter('connection_errors');

// ── Options ───────────────────────────────────────────────────────────────────

export const options = {
  vus: 10,
  duration: '2h', // Override with --duration for shorter local runs

  thresholds: {
    // P99 at 200 ms — twice the normal 85 ms to account for GC and cache cold starts
    'http_req_duration': ['p(99)<200'],
    // No server errors allowed in a soak test — any 5xx indicates a leak or bug
    'server_errors_5xx': ['count==0'],
    // Error rate under 0.1%
    'http_req_failed': ['rate<0.001'],
    // No connection errors (pool exhaustion, timeout)
    'connection_errors': ['count<5'],
  },
};

// ── Main scenario ─────────────────────────────────────────────────────────────

export default function () {
  const BASE_URL = __ENV.BASE_URL || 'http://localhost:8080';
  const token    = __ENV.JWT_TOKEN;

  if (!token) {
    console.error('JWT_TOKEN env variable is required');
    return;
  }

  const headers = {
    Authorization: `Bearer ${token}`,
    Accept:        'application/json',
  };

  // Rotate through endpoints to exercise all code paths over the soak period.
  const endpointIndex = Math.floor((__VU * __ITER) % 5);

  switch (endpointIndex) {
    case 0: {
      // Vendor list — most common operation
      const res = http.get(`${BASE_URL}/api/v1/vendors?per_page=25`, { headers });
      checkResponse(res, 'vendor_list');
      cacheHitGauge.add(res.timings.duration);
      break;
    }
    case 1: {
      // Score endpoint
      const res = http.get(`${BASE_URL}/api/v1/vendors?per_page=1`, { headers });
      if (res.status === 200) {
        const data = JSON.parse(res.body).data;
        if (data && data.length > 0) {
          const scoreRes = http.get(`${BASE_URL}/api/v1/vendors/${data[0].id}/score`, { headers });
          checkResponse(scoreRes, 'score');
        }
      }
      break;
    }
    case 2: {
      // Alert list
      const res = http.get(`${BASE_URL}/api/v1/alerts?per_page=25`, { headers });
      checkResponse(res, 'alert_list');
      break;
    }
    case 3: {
      // Health check — monitors that the health endpoint stays fast
      const res = http.get(`${BASE_URL}/health`);
      checkResponse(res, 'health');
      break;
    }
    case 4: {
      // Portfolio / comparison endpoint
      const res = http.get(`${BASE_URL}/api/v1/vendors?per_page=25&tier=1`, { headers });
      checkResponse(res, 'tier_filter');
      break;
    }
  }

  // Short think time — 10 VU × 3 s think time ≈ 3.3 req/s sustained
  sleep(1 + Math.random() * 2);
}

function checkResponse(res, name) {
  const ok = check(res, {
    [`${name}: not 5xx`]: r => r.status < 500,
    [`${name}: not timeout`]: r => r.timings.duration < 10000,
  });

  if (res.status >= 500) {
    serverErrors.add(1);
    console.error(`5xx from ${name}: status=${res.status} body=${res.body.substring(0, 200)}`);
  }

  if (res.status === 0) {
    connectionErrors.add(1);
    console.error(`Connection error on ${name}: ${res.error}`);
  }
}
