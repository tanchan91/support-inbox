// Counts the messages of one run in MongoDB and in the queues.
// node loadtest/verify.mjs <RUN>   (env: PROJECT, WAIT = seconds to let the worker finish)
import { existsSync, readdirSync, readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { exec, mongosh } from './lib/compose.mjs';

const results = fileURLToPath(new URL('results/', import.meta.url));
const run = process.argv[2];
const files = run && existsSync(results) ? readdirSync(results).filter((f) => f.endsWith(`-${run}.json`)) : [];
if (!/^[\w-]+$/.test(run ?? '') || files.length !== 1) {
  console.error('Cách dùng: node loadtest/verify.mjs <RUN> (cần file kết quả của lần chạy trong loadtest/results/)');
  process.exit(2);
}

const { data } = JSON.parse(readFileSync(results + files[0], 'utf8'));
const accepted = data.metrics.messages_accepted?.values.count ?? 0;
const failed = data.metrics.messages_failed?.values.count ?? 0;
const log = results + files[0].replace(/json$/, 'log');
const failedIds = existsSync(log) ? [...readFileSync(log, 'utf8').matchAll(/FAILED_ID ([\w-]+)/g)].map((m) => m[1]) : [];
if (failedIds.length !== failed) {
  console.error(`File log có ${failedIds.length} id lỗi nhưng k6 đếm ${failed}: không đối chiếu được.`);
  process.exit(2);
}

function stored() {
  return JSON.parse(
    mongosh(`const failed = new Set(${JSON.stringify(failedIds)});
const out = { stored: 0, failedStored: 0, duplicated: [] };
db.messages.aggregate([
  { $match: { externalId: { $regex: '^lt-${run}-' } } },
  { $group: { _id: '$externalId', n: { $sum: 1 } } },
], { allowDiskUse: true }).forEach((d) => {
  out.stored++;
  if (failed.has(d._id)) out.failedStored++;
  if (d.n > 1) out.duplicated.push(d._id);
});
print(JSON.stringify(out));`),
  );
}

const queues = () =>
  JSON.parse(exec('rabbitmq', ['rabbitmqctl', '-q', 'list_queues', 'name', 'messages', '--formatter', 'json']));

// The worker may still be catching up: wait until the queues are empty and the count stops growing.
const deadline = Date.now() + Number(process.env.WAIT || 60) * 1000;
let now = stored();
let waiting = queues();
for (;;) {
  const before = now.stored;
  await new Promise((resolve) => setTimeout(resolve, 2000));
  now = stored();
  waiting = queues();
  const busy = waiting.some((q) => q.name !== 'inbound.dead' && q.messages > 0);
  if ((!busy && now.stored === before) || Date.now() > deadline) break;
}

const storedAccepted = now.stored - now.failedStored;
const missing = Math.max(0, accepted - storedAccepted);
const extra = Math.max(0, storedAccepted - accepted);
console.log(`Lần chạy ${run} (${files[0]})`);
console.log(`Gửi được nhận (202): ${accepted}`);
console.log(`Có trong MongoDB:    ${storedAccepted}`);
console.log(`Thiếu:               ${missing}`);
console.log(`Trùng:               ${now.duplicated.length}${now.duplicated.length ? ` (ví dụ ${now.duplicated.slice(0, 3).join(', ')})` : ''}`);
console.log(`Request lỗi theo k6: ${failed}, trong đó vẫn được lưu: ${now.failedStored}`);
if (extra) console.log(`Thừa:                ${extra} tin có trong MongoDB mà k6 không ghi nhận (lần chạy bị ngắt giữa chừng?)`);
console.log('Tin còn trong queue:');
for (const q of waiting.sort((a, b) => a.name.localeCompare(b.name))) console.log(`  ${q.name}: ${q.messages}`);
process.exit(missing || extra || now.duplicated.length ? 1 : 0);
