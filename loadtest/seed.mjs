// Creates the background data for the load tests, straight into PostgreSQL and MongoDB.
// Run: node loadtest/seed.mjs   (env: PROJECT, TICKETS, MESSAGES)
// No draft requests are created and no reply is left waiting to be emailed.
import { mongosh, psql, PROJECT } from './lib/compose.mjs';
import { channelOf, DOMAIN, statusOf } from './lib/shape.js';

const TICKETS = Number(process.env.TICKETS || 50_000);
const MESSAGES = Number(process.env.MESSAGES || 500_000);

const BODIES = [
  'Chào shop, mình cần hỗ trợ ạ.',
  'Đơn hàng của mình đến nay vẫn chưa được giao, shop kiểm tra giúp mình với.',
  'Mình muốn đổi sang size khác, shop có hỗ trợ không và phí thế nào ạ?',
  'Cảm ơn shop, mình đã nhận được rồi.',
  'Mình thanh toán bằng thẻ và thấy bị trừ tiền hai lần.\nNhờ shop kiểm tra và hoàn lại khoản thừa.',
  'Shop đã ghi nhận yêu cầu và sẽ phản hồi trong hôm nay ạ.',
  'Anh/chị gửi giúp shop ảnh sản phẩm và hóa đơn để shop tạo yêu cầu đổi trả nhé.',
  'Dạ được ạ.',
  'Chào shop,\n\nPhòng hành chính bên mình cần đặt số lượng lớn làm quà tặng nhân viên vào cuối tháng. Shop cho mình hỏi giá theo số lượng, thời gian giao tối thiểu và chi phí khắc logo lên sản phẩm. Mình cần báo giá có hóa đơn VAT để trình duyệt. Mong shop phản hồi sớm, cảm ơn shop nhiều.',
  'Mã giảm giá nhập vào báo hết hạn dù trên trang chủ vẫn còn ghi áp dụng đến cuối tuần.',
  'Shop đã gửi yêu cầu hoàn tiền sang ngân hàng, thường mất 3 đến 5 ngày làm việc để tiền về tài khoản của anh/chị.',
  'Sản phẩm mình nhận bị móp hộp và thiếu phụ kiện, mình có quay video lúc mở hàng.',
];
const SUBJECTS = [
  'Đơn hàng giao trễ', 'Xin đổi size', 'Không đăng nhập được', 'Mã giảm giá không áp dụng được',
  'Hoàn tiền cho đơn đã hủy', 'Xin hóa đơn VAT', 'Đổi địa chỉ giao hàng', 'Bảo hành sản phẩm',
  'Báo giá số lượng lớn', 'Bị trừ tiền hai lần', 'Đơn bị thiếu món', 'Hỏi thời gian giao hàng',
];
const SURNAMES = ['Nguyễn', 'Trần', 'Lê', 'Phạm', 'Hoàng', 'Huỳnh', 'Phan', 'Vũ', 'Võ', 'Đặng', 'Bùi', 'Đỗ', 'Hồ', 'Ngô', 'Dương', 'Lý'];
const MIDDLES = ['Văn', 'Thị', 'Minh', 'Thu', 'Đức', 'Ngọc', 'Quang', 'Thanh', 'Gia', 'Hữu', 'Khánh', 'Bích'];
const GIVEN = ['Anh', 'Bảo', 'Châu', 'Dũng', 'Giang', 'Hà', 'Hằng', 'Huy', 'Khoa', 'Linh', 'Long', 'Mai', 'Nam', 'Oanh', 'Phúc', 'Quân', 'Tâm', 'Thảo', 'Trinh', 'Tuấn', 'Vy', 'Yến'];

// Fixed pseudo random, so a second run computes the same plan and can resume.
const rand = (a, b = 0) => {
  let t = (Math.imul(a, 2654435761) ^ Math.imul(b + 1, 1597334677)) >>> 0;
  t = Math.imul(t ^ (t >>> 15), 2246822519) >>> 0;
  t = Math.imul(t ^ (t >>> 13), 3266489917) >>> 0;
  return ((t ^ (t >>> 16)) >>> 0) / 4294967296;
};

// Messages per ticket: 85% have 2 to 10, a few have 600, the rest share what is left.
function messageCounts() {
  const counts = new Array(TICKETS);
  const medium = [];
  let used = 0;
  for (let i = 1; i <= TICKETS; i++) {
    if (i % 1000 === 7 || i % 5000 === 20) counts[i - 1] = 600;
    else if (rand(i, 1) < 0.85) counts[i - 1] = 2 + Math.floor(rand(i, 2) ** 1.3 * 9);
    else {
      medium.push(i - 1);
      continue;
    }
    used += counts[i - 1];
  }
  const rest = MESSAGES - used;
  const base = Math.floor(rest / medium.length);
  if (!(base >= 2)) throw new Error('MESSAGES quá nhỏ so với TICKETS (nên khoảng gấp 10 lần).');
  medium.forEach((index, n) => (counts[index] = base + (n < rest % medium.length ? 1 : 0)));
  // Move messages between neighbours so the total stays exact but the sizes vary.
  for (let n = 0; n + 1 < medium.length; n += 2) {
    const shift = Math.floor(rand(n, 3) * Math.max(0, Math.min(base - 11, 20)));
    counts[medium[n]] += shift;
    counts[medium[n + 1]] -= shift;
  }
  return counts;
}

const quote = (text) => `'${text.replaceAll("'", "''")}'`;
const array = (values) => `(ARRAY[${values.map(quote).join(',')}])`;
// A stable non-negative number per ticket and purpose.
const hash = (expr, salt) => `(hashtext((${expr})::text || ':${salt}') & 2147483647)`;
const pick = (values, expr, salt) => `${array(values)}[1 + ${hash(expr, salt)} % ${values.length}]`;

function insertTickets(counts) {
  const plan = counts.map((n, index) => {
    const i = index + 1;
    return [i, n, statusOf(i), channelOf(i)].join('\t');
  });
  const shared = Math.ceil(TICKETS / 5);
  psql(`BEGIN;
CREATE TEMP TABLE plan (i int PRIMARY KEY, msgs int, status text, channel text) ON COMMIT DROP;
COPY plan FROM STDIN;
${plan.join('\n')}
\\.
INSERT INTO tickets (channel, customer_ref, customer_email, customer_name, subject, status, last_message_preview, last_message_at, created_at)
SELECT channel, email, email,
  ${pick(SURNAMES, 'c', 'surname')} || ' ' || ${pick(MIDDLES, 'c', 'middle')} || ' ' || ${pick(GIVEN, 'c', 'given')},
  ${pick(SUBJECTS, 'i', 'subject')} || ' (đơn LT-' || i || ')',
  status,
  left(regexp_replace(btrim(${pick(BODIES, 'i', 'last')}, E' \\n'), '\\s+', ' ', 'g'), 140),
  last_at,
  greatest(date_trunc('milliseconds', now()) - interval '90 days',
           last_at - least(msgs * (5 + ${hash('i', 'gap')} % 300), 100000) * interval '1 minute')
FROM (
  SELECT *, 'seed' || c || '@${DOMAIN}' AS email,
    date_trunc('milliseconds', now() - (CASE status
      WHEN 'open' THEN power(${hash('i', 'age')} / 2147483647.0, 2) * 3
      WHEN 'pending' THEN ${hash('i', 'age')} / 2147483647.0 * 14
      ELSE 0.05 + ${hash('i', 'age')} / 2147483647.0 * 87 END) * interval '1 day') AS last_at
  FROM (
    -- Half of the closed tickets belong to repeat customers; the others have one customer each.
    SELECT *, CASE WHEN i % 20 >= 10 THEN 1 + ${hash('i', 'customer')} % ${shared} ELSE i END AS c FROM plan
  ) p
) q
WHERE NOT EXISTS (SELECT 1 FROM tickets WHERE customer_email LIKE 'seed%@${DOMAIN}')
ORDER BY last_at;
COMMIT;
VACUUM ANALYZE tickets;
`);
}

// Runs inside mongosh: builds the messages of every ticket and inserts them in batches.
function buildMessages(rows, counts, bodies, agentId) {
  const rand = (a, b) => {
    const t = Math.imul(Math.imul(a, 2654435761) ^ Math.imul(b + 7, 1597334677), 2246822519) >>> 0;
    return (t ^ (t >>> 16)) >>> 0;
  };
  const hex = (n, width) => n.toString(16).padStart(width, '0');
  let batch = [];
  const flush = () => {
    if (batch.length === 0) return;
    try {
      db.messages.insertMany(batch, { ordered: false });
    } catch (err) {
      // A run that stopped halfway left some messages behind; they have the same _id.
      const errors = [].concat(err.writeErrors ?? []);
      if (errors.length === 0 || errors.some((e) => (e.code ?? e.err?.code) !== 11000)) throw err;
    }
    batch = [];
  };
  for (const [id, i, status, channel, name, created, last, lastBody] of rows) {
    const n = counts[i - 1];
    for (let k = 0; k < n; k++) {
      const r = rand(id, k);
      const isLast = k === n - 1;
      const inbound = isLast ? status === 'open' : k === 0 || r % 10 < 5;
      const at = new Date(created + Math.floor(((last - created) * k) / (n - 1)));
      let body = bodies[r % bodies.length];
      if (r % 7 === 0) body += '\n\n' + bodies[(r >>> 8) % bodies.length];
      if (isLast) body = bodies[lastBody];
      const doc = {
        _id: ObjectId(hex(Math.floor(at.getTime() / 1000), 8) + hex(id, 8) + hex(k, 8)),
        ticketId: Long.fromNumber(id),
        ticketCreatedAt: new Date(created),
        direction: inbound ? 'inbound' : 'outbound',
        channel,
        authorName: inbound ? name : 'Nhân viên demo',
        body,
        createdAt: at,
      };
      if (inbound) doc.externalId = `seed-${i}-${k}`;
      else {
        doc.clientMessageId = `00000000-0000-4000-8000-${hex(id, 6)}${hex(k, 6)}`;
        doc.authorId = Long.fromNumber(agentId);
        const email = channel === 'email';
        doc.delivery = { status: email ? 'sent' : 'unsupported', attempts: email ? 1 : 0, nextAttemptAt: at };
      }
      batch.push(doc);
      if (batch.length === 10000) flush();
    }
  }
  flush();
}

function insertMessages(counts) {
  const ms = (column) => `(extract(epoch FROM ${column}) * 1000)::bigint`;
  // The index of the last body is found again by its preview, so both databases hold the same text.
  const previews = BODIES.map((body) => body.replace(/\s+/g, ' ').trim().slice(0, 140));
  const rows = psql(`SELECT id, substring(subject FROM 'LT-([0-9]+)'), status, channel, customer_name,
    ${ms('created_at')}, ${ms('last_message_at')}, array_position(${array(previews)}, last_message_preview) - 1
    FROM tickets WHERE customer_email LIKE 'seed%@${DOMAIN}' ORDER BY id;`)
    .trim()
    .split('\n')
    .map((line) => {
      const [id, i, status, channel, name, created, last, body] = line.split('\t');
      return [Number(id), Number(i), status, channel, name, Number(created), Number(last), Number(body)];
    });
  if (rows.length !== TICKETS) {
    throw new Error(`PostgreSQL có ${rows.length} ticket seed, không khớp TICKETS=${TICKETS}. Lần seed trước dùng số khác?`);
  }
  const agentId = Number(psql('SELECT min(id) FROM users;').trim());
  mongosh(`(${buildMessages})(${JSON.stringify(rows)}, ${JSON.stringify(counts)}, ${JSON.stringify(BODIES)}, ${agentId});
db.loadtest_seed.insertOne({ _id: 'seed', tickets: ${TICKETS}, messages: ${MESSAGES}, at: new Date() });`);
}

const started = Date.now();
const done = mongosh(`print(JSON.stringify(db.loadtest_seed.findOne({ _id: 'seed' })))`).trim();
if (done !== 'null') {
  const { tickets, messages } = JSON.parse(done);
  console.log(`Đã có dữ liệu seed trong ${PROJECT} (${tickets} ticket, ${messages} tin). Không làm gì.`);
} else {
  const counts = messageCounts();
  console.log(`Tạo ${TICKETS} ticket trong PostgreSQL...`);
  insertTickets(counts);
  console.log(`Tạo ${MESSAGES} tin nhắn trong MongoDB...`);
  insertMessages(counts);
  console.log(`Xong sau ${((Date.now() - started) / 1000).toFixed(1)} giây.`);
}
