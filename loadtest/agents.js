// Calls the API the way agents do. RATE is agent actions per second, not requests.
// node loadtest/run.mjs agents RATE=20 DURATION=1m
import http from 'k6/http';
import { arrivals, BASE, login, named, summary, summaryTrendStats, thresholds } from './lib/common.js';

const LIST = 'GET /api/tickets';
const NEXT_PAGE = 'GET /api/tickets?cursor';
const SEARCH = 'GET /api/tickets?q';
const CUSTOMER = 'GET /api/tickets?customerEmail';
const COUNTS = 'GET /api/tickets/counts';
const TICKET = 'GET /api/tickets/{id}';
const MESSAGES = 'GET /api/tickets/{id}/messages';
const DRAFT = 'GET /api/tickets/{id}/draft';
const REPLY = 'POST /api/tickets/{id}/messages';

// Weights of one action. Agents mostly look at lists (with the counts beside them) and
// open tickets; they search now and then and reply to about a third of what they open.
const ACTIONS = [
  [30, list],
  [15, counts],
  [35, openTicket],
  [8, search],
  [12, reply],
];

export const options = {
  scenarios: { agents: arrivals('act', 10) },
  thresholds: thresholds([LIST, NEXT_PAGE, SEARCH, CUSTOMER, COUNTS, TICKET, MESSAGES, DRAFT, REPLY], 200),
  summaryTrendStats,
};

const random = (values) => values[Math.floor(Math.random() * values.length)];

// Common words, a name, an order code (one match) and a word nothing matches (full scan).
const QUERIES = ['hoàn tiền', 'giao', 'Nguyễn', 'seed123@', 'LT-4567', 'đổi size', 'không-có-gì-khớp'];

export function setup() {
  const cookie = login();
  const get = (query) => http.get(`${BASE}/api/tickets?limit=100${query}`, named('setup', { Cookie: cookie })).json();
  const pages = ['open', 'pending', 'closed'].map((status) => get(`&status=${status}`).tickets);
  const tickets = pages.flat().map((t) => ({ id: t.id, email: t.customerEmail, status: t.status }));
  // Replying to an email ticket would send mail.
  const replyTo = pages
    .slice(0, 2)
    .flat()
    .filter((t) => t.channel !== 'email')
    .map((t) => t.id);
  if (tickets.length === 0 || replyTo.length === 0) throw new Error('Không có ticket, hãy chạy seed.mjs trước.');
  return { cookie, tickets, replyTo };
}

function get(data, path, name) {
  return http.get(`${BASE}${path}`, named(name, { Cookie: data.cookie }));
}

function list(data) {
  const box = random(['open', 'open', 'open', 'pending', 'closed', 'all']);
  const query = box === 'all' ? '' : `status=${box}`;
  const res = get(data, `/api/tickets${query ? `?${query}` : ''}`, LIST);
  // Sometimes the agent scrolls to the next page.
  const cursor = res.status === 200 && res.json('nextCursor');
  if (cursor && Math.random() < 0.2) {
    get(data, `/api/tickets?${query ? `${query}&` : ''}cursor=${cursor}`, NEXT_PAGE);
  }
}

function counts(data) {
  get(data, '/api/tickets/counts', COUNTS);
}

// What the conversation page loads, including the customer panel (open by default).
function openTicket(data) {
  const t = random(data.tickets);
  const headers = { Cookie: data.cookie };
  const requests = [
    ['GET', `${BASE}/api/tickets/${t.id}`, null, named(TICKET, headers)],
    ['GET', `${BASE}/api/tickets/${t.id}/messages`, null, named(MESSAGES, headers)],
    ['GET', `${BASE}/api/tickets?customerEmail=${encodeURIComponent(t.email)}`, null, named(CUSTOMER, headers)],
  ];
  // The page asks for a draft only on an open ticket.
  if (t.status === 'open') requests.push(['GET', `${BASE}/api/tickets/${t.id}/draft`, null, named(DRAFT, headers)]);
  http.batch(requests);
}

function search(data) {
  get(data, `/api/tickets?q=${encodeURIComponent(random(QUERIES))}`, SEARCH);
}

function reply(data) {
  http.post(
    `${BASE}/api/tickets/${random(data.replyTo)}/messages`,
    JSON.stringify({ clientMessageId: crypto.randomUUID(), body: 'Shop đã ghi nhận và sẽ kiểm tra ngay cho anh/chị ạ.' }),
    named(REPLY, { Cookie: data.cookie, 'Content-Type': 'application/json' }),
  );
}

const total = ACTIONS.reduce((sum, [weight]) => sum + weight, 0);

export function act(data) {
  let n = Math.random() * total;
  ACTIONS.find(([weight]) => (n -= weight) < 0)[1](data);
}

export const handleSummary = summary('agents');
