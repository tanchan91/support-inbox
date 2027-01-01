import http from 'k6/http';
import { fail } from 'k6';

export const BASE = __ENV.BASE_URL || 'http://web:8080';
export const RUN = __ENV.RUN || 'manual';
export const DURATION = __ENV.DURATION || '1m';

// "1m30s" -> 90
export function seconds(text) {
  const units = { h: 3600, m: 60, s: 1 };
  let total = 0;
  for (const [, n, unit] of String(text).matchAll(/(\d+)(h|m|s)/g)) total += Number(n) * units[unit];
  if (total === 0) throw new Error(`Thời lượng không hợp lệ: ${text} (ví dụ 30s, 2m)`);
  return total;
}

// STAGES="30s:50,1m:200" ramps from RATE; without it the rate is constant.
const stages = __ENV.STAGES
  ? __ENV.STAGES.split(',').map((stage) => {
      const [duration, target] = stage.split(':');
      return { duration, target: Number(target) };
    })
  : null;

export const totalSeconds = stages ? stages.reduce((sum, s) => sum + seconds(s.duration), 0) : seconds(DURATION);

export function arrivals(exec, defaultRate, extra = {}) {
  const rate = Number(__ENV.RATE || defaultRate);
  const peak = Math.max(rate, ...(stages || []).map((s) => s.target));
  const vus = Math.max(20, Math.ceil(peak / 2));
  const common = { exec, timeUnit: '1s', preAllocatedVUs: vus, maxVUs: vus * 4, ...extra };
  return stages
    ? { executor: 'ramping-arrival-rate', startRate: rate, stages, ...common }
    : { executor: 'constant-arrival-rate', rate, duration: DURATION, ...common };
}

// Request options with the fixed name, so that ids do not create separate series.
export function named(name, headers = {}) {
  return { tags: { name }, headers, timeout: '10s' };
}

// k6 only reports a tagged series that has a threshold, so every name gets them.
export function thresholds(names, p95, extra = {}) {
  const result = { dropped_iterations: ['count==0'], ...extra };
  for (const name of names) {
    result[`http_req_duration{name:${name}}`] = [`p(95)<${p95}`];
    result[`http_req_failed{name:${name}}`] = ['rate<0.001'];
    result[`http_reqs{name:${name}}`] = ['count>=0'];
  }
  return result;
}

export const summaryTrendStats = ['count', 'p(50)', 'p(95)', 'p(99)', 'max'];

export function summary(script) {
  return (data) => {
    const meta = { script, run: RUN, seconds: totalSeconds };
    return { [`/loadtest/results/${script}-${RUN}.json`]: JSON.stringify({ meta, data }, null, 1) };
  };
}

// Returns the session cookie; run once in setup().
export function login() {
  const body = JSON.stringify({
    email: __ENV.AGENT_EMAIL || 'agent@example.com',
    password: __ENV.AGENT_PASSWORD || 'local-agent-password',
  });
  const res = http.post(`${BASE}/api/auth/login`, body, named('setup', { 'Content-Type': 'application/json' }));
  if (res.status !== 200) fail(`Đăng nhập thất bại: HTTP ${res.status}`);
  return `session=${res.cookies.session[0].value}`;
}
