/**
 * VendorShield — k6 load test: baseline API performance
 *
 * Scenarios:
 *   1. Ramp-up:    0 → 50 VU over 2 min (normal traffic growth)
 *   2. Steady state: 50 VU for 5 min (sustained load baseline)
 *   3. Spike:      50 → 200 VU in 30 s, hold 2 min, ramp back (traffic spike)
 *   4. Ramp-down:  200 → 0 VU over 1 min
 *
 * Run:
 *   k6 run --env BASE_URL=https://api-staging.vendorshield.example.com \
 *           --env JWT_TOKEN=<analyst_token> \
 *           tests/load/k6-baseline.js
 *
 * Expected thresholds (post-optimization targets from March 2026):
 *   http_req_duration{scenario:vendor_list}   p(99) < 50 ms
 *   http_req_duration{scenario:vendor_detail} p(99) < 20 ms
 *   http_req_duration{scenario:score}         p(99) < 30 ms
 *   http_req_duration{scenario:alert_list}    p(99) < 40 ms
 *   http_req_failed                           < 0.1%
 */

import http from 'k6/http';
import { check, group, sleep } from 'k6';
import { Counter, Rate, Trend } from 'k6/metrics';

// ── Custom metrics ────────────────────────────────────────────────────────────

const cacheHitRate    = new Rate('cache_hit_rate');
const rateLimitErrors = new Counter('rate_limit_errors');
const authErrors      = new Counter('auth_errors');
const p99VendorList   = new Trend('p99_vendor_list', true);

// ── Test options ──────────────────────────────────────────────────────────────

export const options = {
  scenarios: {
    ramp_up: {
      executor: 'ramping-vus',
      startVUs: 0,
      stages: [
        { duration: '2m', target: 50 },   // ramp to 50 VU
        { duration: '5m', target: 50 },   // hold at 50 VU (steady state)
        { duration: '30s', target: 200 }, // spike to 200 VU
        { duration: '2m', target: 200 },  // hold spike
        { duration: '1m', target: 0 },    // ramp down
      ],
      gracefulRampDown: '30s',
    },
  },

  thresholds: {
    // Overall error rate must stay below 0.1%
    'http_req_failed': [{ threshold: 'rate<0.001', abortOnFail: false }],

    // P99 latency thresholds per endpoint family
    'http_req_duration{endpoint:vendor_list}':   ['p(99)<50'],
    'http_req_duration{endpoint:vendor_detail}': ['p(99)<20'],
    'http_req_duration{endpoint:score}':         ['p(99)<30'],
    'http_req_duration{endpoint:alert_list}':    ['p(99)<40'],
    'http_req_duration{endpoint:score_history}': ['p(99)<100'],

    // Rate-limit responses should be < 0.5% (our limits are generous for analysts)
    'rate_limit_errors': ['count<50'],
  },

  // Output results to JSON for CI artifact upload
  summaryTrendStats: ['min', 'med', 'avg', 'p(90)', 'p(95)', 'p(99)', 'max'],
};

// ── Setup: create auth token and load vendor IDs ──────────────────────────────

export function setup() {
  const baseURL = __ENV.BASE_URL || 'http://localhost:8080';
  const token   = __ENV.JWT_TOKEN;

  if (!token) {
    throw new Error('JWT_TOKEN env variable is required');
  }

  // Fetch the first page of vendors to get real IDs for detail calls.
  const res = http.get(`${baseURL}/api/v1/vendors?per_page=10`, {
    headers: { Authorization: `Bearer ${token}` },
  });

  if (res.status !== 200) {
    throw new Error(`Setup failed — vendor list returned ${res.status}: ${res.body}`);
  }

  const body = JSON.parse(res.body);
  const vendorIDs = body.data.map(v => v.id);

  return { baseURL, token, vendorIDs };
}

// ── Main scenario ─────────────────────────────────────────────────────────────

export default function (data) {
  const { baseURL, token, vendorIDs } = data;

  const headers = {
    Authorization: `Bearer ${token}`,
    Accept:        'application/json',
  };

  // Simulate a realistic analyst dashboard session:
  // 1. Load vendor list (most common operation)
  // 2. Pick a random vendor and view details
  // 3. Load its risk score
  // 4. Check recent alerts
  // 5. Occasionally load score history chart

  group('vendor_list', () => {
    const page    = Math.floor(Math.random() * 5) + 1;
    const tier    = Math.random() < 0.4 ? `&tier=${Math.floor(Math.random() * 3) + 1}` : '';
    const res = http.get(
      `${baseURL}/api/v1/vendors?page=${page}&per_page=25${tier}`,
      { headers, tags: { endpoint: 'vendor_list' } },
    );

    const ok = check(res, {
      'vendor list: status 200': r => r.status === 200,
      'vendor list: has data':   r => {
        try { return JSON.parse(r.body).data.length > 0; } catch { return false; }
      },
      'vendor list: has meta':   r => {
        try { return JSON.parse(r.body).meta !== undefined; } catch { return false; }
      },
    });

    if (res.status === 429) rateLimitErrors.add(1);
    if (res.status === 401) authErrors.add(1);

    // Check if the response came from cache (< 5 ms is a strong signal)
    cacheHitRate.add(res.timings.duration < 5);
    p99VendorList.add(res.timings.duration);
  });

  sleep(0.2 + Math.random() * 0.3); // 200–500 ms think time

  // Pick a random vendor from the preloaded list.
  if (vendorIDs.length > 0) {
    const vendorID = vendorIDs[Math.floor(Math.random() * vendorIDs.length)];

    group('vendor_detail', () => {
      const res = http.get(
        `${baseURL}/api/v1/vendors/${vendorID}`,
        { headers, tags: { endpoint: 'vendor_detail' } },
      );

      check(res, {
        'vendor detail: status 200 or 404': r => r.status === 200 || r.status === 404,
      });
      if (res.status === 429) rateLimitErrors.add(1);
    });

    sleep(0.1 + Math.random() * 0.2);

    group('vendor_score', () => {
      const res = http.get(
        `${baseURL}/api/v1/vendors/${vendorID}/score`,
        { headers, tags: { endpoint: 'score' } },
      );

      check(res, {
        'score: status 200 or 404': r => r.status === 200 || r.status === 404,
      });
      if (res.status === 429) rateLimitErrors.add(1);
    });

    sleep(0.1);

    // 30% of sessions view score history.
    if (Math.random() < 0.3) {
      group('score_history', () => {
        const to   = new Date().toISOString();
        const from = new Date(Date.now() - 7 * 24 * 60 * 60 * 1000).toISOString();
        const res  = http.get(
          `${baseURL}/api/v1/vendors/${vendorID}/history?from=${from}&to=${to}&interval=1h`,
          { headers, tags: { endpoint: 'score_history' } },
        );

        check(res, {
          'history: status 200 or 404': r => r.status === 200 || r.status === 404,
        });
      });
      sleep(0.1);
    }
  }

  // Alert list — every session checks recent alerts.
  group('alert_list', () => {
    const res = http.get(
      `${baseURL}/api/v1/alerts?per_page=25`,
      { headers, tags: { endpoint: 'alert_list' } },
    );

    check(res, {
      'alerts: status 200': r => r.status === 200,
    });
    if (res.status === 429) rateLimitErrors.add(1);
  });

  // Think time between sessions: simulate user reading results.
  sleep(1 + Math.random() * 2);
}

// ── Teardown: print summary ───────────────────────────────────────────────────

export function teardown(data) {
  console.log(`Load test complete. Base URL: ${data.baseURL}`);
  console.log(`Tested with ${data.vendorIDs.length} real vendor IDs`);
}

// ── Custom summary handler ────────────────────────────────────────────────────

export function handleSummary(data) {
  const now = new Date().toISOString().replace(/[:.]/g, '-');
  return {
    [`tests/load/results/baseline-${now}.json`]: JSON.stringify(data, null, 2),
    'stdout': textSummary(data),
  };
}

function textSummary(data) {
  const m = data.metrics;
  const lines = [
    '=== VendorShield Load Test Summary ===',
    `Total requests:    ${m.http_reqs?.values?.count ?? 'N/A'}`,
    `Failed requests:   ${m.http_req_failed?.values?.passes ?? 'N/A'}`,
    `Rate limit errors: ${m.rate_limit_errors?.values?.count ?? 0}`,
    `Auth errors:       ${m.auth_errors?.values?.count ?? 0}`,
    '',
    `Vendor list P99:   ${m['http_req_duration{endpoint:vendor_list}']?.values?.['p(99)']?.toFixed(1) ?? 'N/A'} ms`,
    `Vendor detail P99: ${m['http_req_duration{endpoint:vendor_detail}']?.values?.['p(99)']?.toFixed(1) ?? 'N/A'} ms`,
    `Score P99:         ${m['http_req_duration{endpoint:score}']?.values?.['p(99)']?.toFixed(1) ?? 'N/A'} ms`,
    `Alert list P99:    ${m['http_req_duration{endpoint:alert_list}']?.values?.['p(99)']?.toFixed(1) ?? 'N/A'} ms`,
  ];
  return lines.join('\n');
}
