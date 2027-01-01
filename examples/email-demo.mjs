// Plays a customer who writes by email: sends mail to /api/inbound/email and answers the agent's mail seen in Mailpit.
// Run: node examples/email-demo.mjs send "<text>" | reply "<text>" | check
// Needs Node 24+ and no packages to install. Local hosts only, like seed-demo.mjs.
import { randomBytes, randomUUID } from 'node:crypto';

const API_URL = process.env.API_URL ?? 'http://localhost:3000';
const MAILPIT_URL = process.env.MAILPIT_URL ?? 'http://localhost:8025';
const INBOUND_TOKEN = process.env.INBOUND_TOKEN ?? 'local-inbound-token';
const AGENT_EMAIL = process.env.SEED_AGENT_EMAIL ?? 'agent@example.com';
const AGENT_PASSWORD = process.env.SEED_AGENT_PASSWORD ?? 'local-agent-password';

// Customer used by send and reply; check makes a new address on every run
const DEFAULT_CUSTOMER = { name: 'Khách email demo', email: 'khach.email@example.com' };
const WAIT_MS = 20_000;

if (Number(process.versions.node.split('.')[0]) < 24) {
  console.error('Cần Node 24 trở lên.');
  process.exit(1);
}
for (const url of [API_URL, MAILPIT_URL]) {
  const host = new URL(url).hostname;
  if (!['localhost', '127.0.0.1', '[::1]'].includes(host)) {
    console.error(`Từ chối chạy: ${url} phải là localhost, 127.0.0.1 hoặc [::1], hiện là ${host}.`);
    process.exit(1);
  }
}

class DemoError extends Error {}
const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
const parseJson = (text) => {
  try {
    return text ? JSON.parse(text) : null;
  } catch {
    return null;
  }
};
const domainOf = (email) => email.split('@')[1];

// Calls fn until it returns a truthy value, for at most WAIT_MS. An error thrown by fn stops the wait at once.
async function waitFor(label, fn) {
  const deadline = Date.now() + WAIT_MS;
  for (;;) {
    const value = await fn();
    if (value) return value;
    if (Date.now() >= deadline) throw new DemoError(`hết ${WAIT_MS / 1000} giây mà chưa có: ${label}`);
    await sleep(500);
  }
}

// RFC 2047 encoded words, cut between characters so that no UTF-8 sequence is split
function encodeWords(text) {
  const parts = [];
  let current = '';
  for (const ch of text) {
    if (Buffer.byteLength(current + ch) > 45) {
      parts.push(current);
      current = '';
    }
    current += ch;
  }
  if (current) parts.push(current);
  return parts.map((p) => `=?UTF-8?B?${Buffer.from(p, 'utf8').toString('base64')}?=`).join(' ');
}

// A plain text RFC 822 message: CRLF line endings, UTF-8 body in base64
function buildMail({ from, subject, messageId, inReplyTo, body }) {
  const headers = [
    `From: ${from.name ? `${encodeWords(from.name)} ` : ''}<${from.email}>`,
    'To: support@example.com',
    `Subject: ${encodeWords(subject)}`,
    `Date: ${new Date().toUTCString()}`,
    `Message-ID: ${messageId}`,
  ];
  if (inReplyTo) headers.push(`In-Reply-To: ${inReplyTo}`, `References: ${inReplyTo}`);
  headers.push('MIME-Version: 1.0', 'Content-Type: text/plain; charset=UTF-8', 'Content-Transfer-Encoding: base64');
  const encoded = (Buffer.from(body, 'utf8').toString('base64').match(/.{1,76}/g) ?? []).join('\r\n');
  return `${headers.join('\r\n')}\r\n\r\n${encoded}\r\n`;
}

// The first line of the text, cut to 60 characters
const subjectOf = (text) => [...text.split('\n')[0].trim()].slice(0, 60).join('');
const replySubject = (subject) => (/^re:/i.test(subject) ? subject : `Re: ${subject}`);

async function postInbound(raw) {
  const res = await fetch(new URL('/api/inbound/email', API_URL), {
    method: 'POST',
    headers: { 'content-type': 'message/rfc822', 'x-inbound-token': INBOUND_TOKEN },
    body: raw,
  });
  const text = await res.text();
  const data = parseJson(text);
  if (res.status !== 202) throw new DemoError(`nhận thư trả HTTP ${res.status}: ${data?.error?.message ?? text}`);
  if (data?.status !== 'accepted') throw new DemoError(`thư bị bỏ qua (${data?.status}), kiểm tra From và Auto-Submitted`);
}

async function sendAsCustomer(customer, body) {
  await postInbound(buildMail({
    from: customer,
    subject: subjectOf(body),
    messageId: `<demo-${randomUUID()}@${domainOf(customer.email)}>`,
    body,
  }));
}

// Mailpit answers with the newest messages first
async function mailpit(path) {
  const res = await fetch(new URL(path, MAILPIT_URL));
  if (!res.ok) throw new DemoError(`Mailpit trả HTTP ${res.status} khi gọi ${path}`);
  return res.json();
}

const angled = (id) => (id.startsWith('<') ? id : `<${id}>`);

// The newest mail Mailpit holds for this address, with its plain text; null if there is none
async function latestMailTo(address) {
  const { messages } = await mailpit('/api/v1/messages?limit=200');
  const summary = messages.find((m) => m.To?.some((t) => t.Address?.toLowerCase() === address));
  if (!summary) return null;
  const detail = await mailpit(`/api/v1/message/${summary.ID}`);
  return {
    messageId: angled(detail.MessageID),
    subject: detail.Subject ?? '',
    date: new Date(detail.Date ?? Date.now()),
    text: (detail.Text ?? '').replace(/\r\n/g, '\n'),
    fromName: detail.From?.Name ?? '',
    fromEmail: detail.From?.Address ?? '',
  };
}

// Quotes the agent's mail the way mail clients do: the answer, an intro line ending in ":", then every line prefixed with "> "
function quoteAbove(answer, original) {
  const when = original.date.toLocaleString('vi-VN', { dateStyle: 'short', timeStyle: 'short' });
  const who = original.fromName ? `${original.fromName} <${original.fromEmail}>` : original.fromEmail;
  const quoted = original.text.trim().split('\n').map((line) => (line ? `> ${line}` : '>'));
  return [answer, '', `Vào ${when}, ${who} đã viết:`, ...quoted].join('\r\n');
}

async function replyTo(customer, original, answer) {
  await postInbound(buildMail({
    from: customer,
    subject: replySubject(original.subject),
    messageId: `<demo-${randomUUID()}@${domainOf(customer.email)}>`,
    inReplyTo: original.messageId,
    body: quoteAbove(answer, original),
  }));
}

async function replyAsCustomer(customer, answer) {
  const original = await latestMailTo(customer.email);
  if (!original) {
    throw new DemoError(`chưa có thư nào gửi tới ${customer.email} trong Mailpit. Hãy chạy "send" và chờ nhân viên trả lời trước.`);
  }
  await replyTo(customer, original, answer);
}

// Agent API, logged in as in seed-demo.mjs
let cookie = '';
async function agentLogin() {
  const res = await fetch(new URL('/api/auth/login', API_URL), {
    method: 'POST',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify({ email: AGENT_EMAIL, password: AGENT_PASSWORD }),
  });
  const session = res.ok ? res.headers.getSetCookie().find((c) => c.startsWith('session=')) : undefined;
  if (!session) {
    throw new DemoError(`đăng nhập nhân viên thất bại (HTTP ${res.status}), kiểm tra SEED_AGENT_EMAIL và SEED_AGENT_PASSWORD`);
  }
  cookie = session.split(';')[0];
}

async function agentApi(method, path, body) {
  const res = await fetch(new URL(path, API_URL), {
    method,
    headers: { 'content-type': 'application/json', cookie },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  const text = await res.text();
  const data = parseJson(text);
  if (!res.ok) throw new DemoError(`API trả HTTP ${res.status} ${data?.error?.code ?? ''}: ${data?.error?.message ?? text}`);
  return data;
}

// The email ticket of this customer, or null while the worker has not written it yet
async function emailTicketOf(address) {
  const page = await agentApi('GET', `/api/tickets?${new URLSearchParams({ customerEmail: address, limit: '20' })}`);
  return page.tickets.find((t) => t.channel === 'email') ?? null;
}

async function ticketMessages(ticketId) {
  return (await agentApi('GET', `/api/tickets/${ticketId}/messages`)).messages;
}

let stepNo = 0;
function step(text) {
  stepNo++;
  console.log(`[${stepNo}] ${text}...`);
}

async function check() {
  const stamp = `${Date.now().toString(36)}${randomBytes(2).toString('hex')}`;
  const customer = { name: 'Khách kiểm tra', email: `khach.${stamp}@example.com` };
  const question = `Tin kiểm tra ${stamp}: tôi chưa nhận được email xác nhận.`;
  const reply = `Chào bạn, shop đã nhận tin và đang kiểm tra. Mã ${stamp}.`;
  const answer = `Cảm ơn shop, mình đã nhận được trả lời. Mã ${stamp}.`;

  step(`Khách ${customer.email} gửi thư`);
  await sendAsCustomer(customer, question);

  step('Chờ ticket email xuất hiện qua API nhân viên');
  await agentLogin();
  const ticket = await waitFor(`ticket email của ${customer.email}`, () => emailTicketOf(customer.email));
  await waitFor('tin của khách trong ticket', async () =>
    (await ticketMessages(ticket.id)).find((m) => m.direction === 'inbound' && m.body.trim() === question));

  step(`Nhân viên trả lời trong ticket #${ticket.id}`);
  const sent = await agentApi('POST', `/api/tickets/${ticket.id}/messages`, { clientMessageId: randomUUID(), body: reply });

  step('Chờ sender gửi thư (delivery "sent")');
  await waitFor('trạng thái "sent" của tin trả lời', async () => {
    const msg = (await ticketMessages(ticket.id)).find((m) => m.id === sent.message.id);
    if (msg?.delivery?.status === 'failed') {
      throw new DemoError(`sender không gửi được thư (${msg.delivery.error}), xem log của sender`);
    }
    return msg?.delivery?.status === 'sent';
  });

  step('Chờ thư trả lời xuất hiện trong Mailpit');
  const mail = await waitFor(`thư trả lời trong Mailpit tới ${customer.email}`, async () => {
    const latest = await latestMailTo(customer.email);
    return latest?.text.includes(reply) ? latest : null;
  });

  step('Khách trả lời bằng email, kèm phần trích dẫn');
  await replyTo(customer, mail, answer);

  step('Kiểm tra tin đã vào đúng ticket và phần trích dẫn đã bị bỏ');
  const landed = await waitFor('tin trả lời của khách trong ticket', async () =>
    (await ticketMessages(ticket.id)).find((m) => m.direction === 'inbound' && m.body.includes(answer)));
  if (landed.body.trim() !== answer) {
    throw new DemoError(`nội dung khách còn phần trích dẫn: "${landed.body.slice(0, 120)}"`);
  }
  const sameTicket = await emailTicketOf(customer.email);
  if (sameTicket?.id !== ticket.id) {
    throw new DemoError(`tin trả lời vào ticket #${sameTicket?.id}, không phải ticket #${ticket.id}`);
  }
  console.log(`Xong: luồng email hoạt động trọn vẹn trong ticket #${ticket.id}.`);
}

function usage() {
  console.error([
    'Cách dùng:',
    '  node examples/email-demo.mjs send "<nội dung>"   khách gửi một thư mới',
    '  node examples/email-demo.mjs reply "<nội dung>"  khách trả lời thư mới nhất trong Mailpit',
    '  node examples/email-demo.mjs check               chạy toàn bộ luồng và kiểm tra kết quả',
  ].join('\n'));
  process.exit(1);
}

async function main() {
  const [command, text] = process.argv.slice(2);
  if (command === 'check') return check();
  if (command !== 'send' && command !== 'reply') usage();
  if (!text?.trim()) usage();
  if (command === 'send') {
    await sendAsCustomer(DEFAULT_CUSTOMER, text);
    console.log(`Đã gửi thư từ ${DEFAULT_CUSTOMER.email}.`);
  } else {
    await replyAsCustomer(DEFAULT_CUSTOMER, text);
    console.log(`Đã gửi thư trả lời từ ${DEFAULT_CUSTOMER.email}.`);
  }
}

try {
  await main();
} catch (err) {
  const cause = err.cause?.message ? ` (${err.cause.message})` : '';
  console.error(`Lỗi: ${err.message}${cause}`);
  process.exit(1);
}
