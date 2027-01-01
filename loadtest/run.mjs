// Runs a k6 script in a container on the network of the stack under test.
// node loadtest/run.mjs <script> [KEY=VALUE ...]   (env: PROJECT)
import { spawnSync } from 'node:child_process';
import { existsSync, mkdirSync, readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { PROJECT } from './lib/compose.mjs';

const dir = fileURLToPath(new URL('.', import.meta.url));
const [scriptArg, ...pairs] = process.argv.slice(2);
const script = scriptArg?.replace(/\.js$/, '');
if (!script || !existsSync(`${dir}${script}.js`) || pairs.some((p) => !/^\w+=/.test(p))) {
  console.error('Cách dùng: node loadtest/run.mjs <inbound|agents|inbox-open> [KEY=VALUE ...]');
  process.exit(2);
}

const env = Object.fromEntries(pairs.map((p) => [p.slice(0, p.indexOf('=')), p.slice(p.indexOf('=') + 1)]));
env.RUN ||= Date.now().toString(36);
const base = `${script}-${env.RUN}`;
mkdirSync(`${dir}results`, { recursive: true });
// A reused RUN would repeat externalIds, and the worker would drop them as duplicates.
if (existsSync(`${dir}results/${base}.json`)) {
  console.error(`RUN=${env.RUN} đã dùng rồi, hãy chọn mã khác.`);
  process.exit(2);
}

console.log(`Chạy ${script} trên ${PROJECT}, RUN=${env.RUN}`);
const docker = spawnSync(
  'docker',
  [
    'run', '--rm', '--network', `${PROJECT}_default`,
    // On Linux the container user must be able to write the results.
    ...(process.platform === 'linux' ? ['--user', `${process.getuid()}:${process.getgid()}`] : []),
    '-v', `${dir}:/loadtest`, '-e', 'K6_NO_USAGE_REPORT=true', 'grafana/k6:2.4.0',
    'run', '--quiet', '--console-output', `/loadtest/results/${base}.log`,
    ...Object.entries(env).flatMap(([k, v]) => ['-e', `${k}=${v}`]),
    `/loadtest/${script}.js`,
  ],
  { stdio: 'inherit' },
);

const file = `${dir}results/${base}.json`;
if (!existsSync(file)) {
  console.error('k6 không ghi được kết quả.');
  process.exit(docker.status || 1);
}
const { meta, data } = JSON.parse(readFileSync(file, 'utf8'));
const metrics = data.metrics;
const ms = (v) => (v === undefined ? '-' : v.toFixed(v < 10 ? 1 : 0));

const rows = [];
for (const key of Object.keys(metrics).sort()) {
  const name = key.match(/^http_req_duration\{name:(.*)\}$/)?.[1];
  if (!name) continue;
  const count = metrics[`http_reqs{name:${name}}`]?.values.count ?? 0;
  if (count === 0) continue;
  const v = metrics[key].values;
  rows.push({
    request: name,
    count,
    'rate/s': (count / meta.seconds).toFixed(1),
    'errors %': (100 * metrics[`http_req_failed{name:${name}}`].values.rate).toFixed(2),
    p50: ms(v['p(50)']),
    p95: ms(v['p(95)']),
    p99: ms(v['p(99)']),
    max: ms(v.max),
  });
}
console.log('\nThời gian tính bằng ms.');
console.table(rows);

for (const name of ['event_latency', 'reload_duration', 'probe_send_lag']) {
  const v = metrics[name]?.values;
  if (v) console.log(`${name}: n=${v.count} p50=${ms(v['p(50)'])} p95=${ms(v['p(95)'])} p99=${ms(v['p(99)'])} max=${ms(v.max)} ms`);
}
if (metrics.event_delivered) {
  const { passes, fails } = metrics.event_delivered.values;
  console.log(`Sự kiện thăm dò đến socket: ${passes}/${passes + fails}`);
}
for (const name of ['messages_accepted', 'messages_failed', 'events_received', 'ws_closed_by_server']) {
  if (metrics[name]) console.log(`${name}: ${metrics[name].values.count}`);
}
if (script === 'inbox-open' && !metrics.ws_closed_by_server) console.log('ws_closed_by_server: 0');
console.log(`dropped_iterations: ${metrics.dropped_iterations?.values.count ?? 0}`);

const crossed = Object.entries(metrics).flatMap(([name, m]) =>
  Object.entries(m.thresholds ?? {})
    .filter(([, t]) => !t.ok)
    .map(([expr]) => `${name} ${expr}`),
);
console.log(crossed.length ? `KHÔNG ĐẠT:\n  ${crossed.join('\n  ')}` : 'Đạt mọi ngưỡng.');
console.log(`Kết quả: ${file}`);
process.exit(docker.status ?? 1);
