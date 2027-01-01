// Calls the system about 20 times per second and reports failures, to see whether customers would
// notice a rollout or a dead pod. Stops after a minute, or earlier with Ctrl+C.
//
//   node k8s/watch.mjs        one minute
//   node k8s/watch.mjs 120    two minutes
const BASE = process.env.API_URL ?? 'http://localhost:3500';
// Each goes through nginx to a different process. Without a login or a body the right answer is a
// 4xx, which still proves that the process answered. Only 5xx and broken connections count.
const TARGETS = [
  { name: 'web', path: '/' },
  { name: 'api', path: '/api/auth/me' },
  { name: 'intake', path: '/api/inbound/messages' },
];

const totals = new Map(TARGETS.map(({ name }) => [name, { ok: 0, failed: 0 }]));
let problems = new Map();

async function probe({ name, path }) {
  let problem;
  try {
    const res = await fetch(BASE + path, { signal: AbortSignal.timeout(5000) });
    await res.arrayBuffer();
    if (res.status >= 500) problem = `${name} ${res.status}`;
  } catch (error) {
    problem = `${name} ${error.cause?.code ?? error.name}`;
  }
  totals.get(name)[problem ? 'failed' : 'ok']++;
  if (problem) problems.set(problem, (problems.get(problem) ?? 0) + 1);
}

function summary() {
  return [...totals].map(([name, { ok, failed }]) => `${name} ${ok} được, ${failed} lỗi`).join(' · ');
}

let next = 0;
setInterval(() => void probe(TARGETS[next++ % TARGETS.length]), 50);
setInterval(() => {
  const detail = [...problems].map(([problem, count]) => `${problem} ×${count}`).join(', ');
  problems = new Map();
  console.log(`${new Date().toLocaleTimeString('vi-VN')}  ${detail || 'ổn'}  (${summary()})`);
}, 1000);
function finish() {
  console.log(`\nTổng: ${summary()}`);
  process.exit(0);
}
process.on('SIGINT', finish);
setTimeout(finish, (Number(process.argv[2]) || 60) * 1000);
