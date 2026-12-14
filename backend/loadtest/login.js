// Load test for the Safe API — "login" scenario (SELECT user + bcrypt, no DB write during the run).
// setup() creates a dedicated test user and teardown() removes it, so the script is self-contained.
// Usage: k6 run login.js --env API_KEY=<api-key> [--env BASE_URL=http://host:port] [--env TEST_EMAIL=...]
import http from 'k6/http';
import { check } from 'k6';

const BASE = __ENV.BASE_URL || 'http://192.168.10.60:30001';
const API_KEY = __ENV.API_KEY;
const PASS = __ENV.TEST_PASS || 'LoadTest123!';
const headers = { 'Content-Type': 'application/json', 'X-API-Key': API_KEY };

export const options = {
  // Staged ramp: each plateau is held long enough for metrics to stabilize.
  stages: [
    { duration: '15s', target: 10 },
    { duration: '30s', target: 10 },
    { duration: '15s', target: 25 },
    { duration: '30s', target: 25 },
    { duration: '15s', target: 50 },
    { duration: '30s', target: 50 },
    { duration: '15s', target: 100 },
    { duration: '30s', target: 100 },
    { duration: '15s', target: 0 },
  ],
  thresholds: {
    http_req_duration: ['p(95)<1000'], // service considered "healthy" while p95 < 1s
    http_req_failed: ['rate<0.01'],    // fewer than 1% failed requests
  },
};

export function setup() {
  // Dedicated test user (201 = created; 500 "email déjà utilisé" = reused as-is).
  const email = __ENV.TEST_EMAIL || `loadtest-${Date.now()}@perf.local`;
  const created = http.post(
    `${BASE}/api/v1/users`,
    JSON.stringify({ email, password: PASS, firstname: 'Load', name: 'Test' }),
    { headers },
  );
  check(created, { 'test user created or reused': (r) => r.status === 201 || r.status === 500 });
  // JWT needed by teardown() to delete the user afterwards.
  const login = http.post(`${BASE}/api/v1/login`, JSON.stringify({ email, password: PASS }), { headers });
  let token = '';
  try {
    token = (login.json() || {}).token || '';
  } catch (e) {
    // Login failed; teardown will skip the deletion.
  }
  return { email, token };
}

export default function (data) {
  const res = http.post(
    `${BASE}/api/v1/login`,
    JSON.stringify({ email: data.email, password: PASS }),
    { headers, timeout: '30s' },
  );
  check(res, { 'login 200': (r) => r.status === 200 });
}

export function teardown(data) {
  if (data && data.token) {
    const del = http.del(`${BASE}/api/v1/users/${data.email}`, null, {
      headers: { 'X-API-Key': API_KEY, Authorization: `Bearer ${data.token}` },
    });
    check(del, { 'test user deleted': (r) => r.status === 200 });
  }
}