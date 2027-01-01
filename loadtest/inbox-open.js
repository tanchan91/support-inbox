// AGENTS browsers keep the inbox open while messages arrive at RATE.
// node loadtest/run.mjs inbox-open AGENTS=20 RATE=5 DURATION=1m
//
// How event latency is measured, given that VUs share no memory: setup() creates PROBES
// tickets and picks a start time T0. One probe VU sends message n at exactly
// T0 + n * PROBE_MS to ticket n % PROBES. An event carries only the ticket id, but every
// browser knows T0, so it can tell which message the event belongs to: the latest one
// scheduled for that ticket. All VUs run in one k6 process and share its clock. The value
// covers sending, queue, worker, Redis and WebSocket, plus any lateness of the probe VU
// (probe_send_lag), so it never understates. Only the first event of a message counts:
// the assistant sends another one a few seconds later. It is wrong only if an event is
// later than PROBES * PROBE_MS (10 s by default). If the first event is lost (api restart),
// the assistant's one is counted instead and shows up as about 4 s of latency, not as a loss.
import http from 'k6/http';
import { sleep } from 'k6';
import { Counter, Rate, Trend } from 'k6/metrics';
import { WebSocket } from 'k6/websockets';
import { arrivals, BASE, login, named, RUN, summary, summaryTrendStats, thresholds, totalSeconds } from './lib/common.js';
import { INBOUND, send, sendMessage } from './lib/inbound.js';
import { DOMAIN } from './lib/shape.js';

const AGENTS = Number(__ENV.AGENTS || 20);
const PROBES = 10;
const PROBE_MS = Number(__ENV.PROBE_MS || 1000);
const LEAD_MS = 3000; // time for the browsers to connect
const DRAIN_MS = 5000; // time for the last events and reloads
const SLOTS = Math.floor((totalSeconds * 1000) / PROBE_MS);

// The same values as coalesce.ts, invalidation.ts, connection.ts and polling.ts. GAP=0 is how the
// page behaved before it spaced out the reloads of the list.
const COALESCE_MS = 150;
const LIST_GAP_MS = Number(__ENV.GAP || 1000);
const POLL_CONNECTED_MS = 60000;
const POLL_OFFLINE_MS = 5000;

const LIST = 'GET /api/tickets';
const COUNTS = 'GET /api/tickets/counts';
const ME = 'GET /api/auth/me';

const eventLatency = new Trend('event_latency', true);
const eventDelivered = new Rate('event_delivered');
const probeLag = new Trend('probe_send_lag', true);
const reloadDuration = new Trend('reload_duration', true);
const events = new Counter('events_received');
const closedByServer = new Counter('ws_closed_by_server');

export const options = {
  scenarios: {
    browsers: {
      executor: 'per-vu-iterations',
      exec: 'browser',
      vus: AGENTS,
      iterations: 1,
      maxDuration: `${totalSeconds + 60}s`,
    },
    messages: arrivals('message', 5, { startTime: `${LEAD_MS}ms` }),
    probe: { executor: 'per-vu-iterations', exec: 'probe', vus: 1, iterations: 1, maxDuration: `${totalSeconds + 60}s` },
  },
  thresholds: thresholds([LIST, COUNTS, INBOUND], 300, {
    event_latency: ['p(95)<1000'],
    event_delivered: ['rate>0.999'],
    ws_closed_by_server: ['count==0'],
  }),
  summaryTrendStats,
};

const probeCustomer = (j) => ({ channel: 'zalo', email: `probe-${RUN}-${j}@${DOMAIN}` });

export function setup() {
  const cookie = login();
  for (let j = 0; j < PROBES; j++) send(`s${j}`, probeCustomer(j), 'Tin mở ticket thăm dò', 'setup');
  const probes = [];
  for (let j = 0; j < PROBES; j++) {
    const url = `${BASE}/api/tickets?customerEmail=${encodeURIComponent(probeCustomer(j).email)}`;
    for (let attempt = 0; probes.length === j; attempt++) {
      if (attempt === 100) throw new Error('Worker không tạo ticket thăm dò sau 10 giây.');
      const ticket = http.get(url, named('setup', { Cookie: cookie })).json('tickets.0');
      if (ticket) probes.push(ticket.id);
      else sleep(0.1);
    }
  }
  // The assistant's event for these messages comes 3 s later; let it pass before T0.
  sleep(4);
  return { cookie, probes, t0: Date.now() + LEAD_MS };
}

export const message = sendMessage;

export function probe(data) {
  for (let n = 0; n < SLOTS; n++) {
    const due = data.t0 + n * PROBE_MS;
    sleep(Math.max(0, due - Date.now()) / 1000);
    probeLag.add(Date.now() - due);
    send(`p${n}`, probeCustomer(n % PROBES), `Tin thăm dò ${n}`, INBOUND);
  }
}

// One browser with the "Cần trả lời" list open.
export function browser(data) {
  const end = data.t0 + totalSeconds * 1000 + DRAIN_MS;
  const headers = { Cookie: data.cookie };
  const seen = new Array(SLOTS).fill(false);
  let stopping = false;
  let socket;
  let connected = false;
  let attempts = 0;
  let requested = false;
  let running = false;
  let lastStart = 0;
  let timer;
  let pollTimer;
  let retryTimer;

  const get = (path, name) => http.asyncRequest('GET', `${BASE}${path}`, null, named(name, headers));
  // What invalidation.ts refetches on this page, both at once.
  const load = () => Promise.all([get('/api/tickets?status=open', LIST), get('/api/tickets/counts', COUNTS)]);

  // Same logic as coalesce.ts: wait 150 ms, never two reloads at once, starts LIST_GAP_MS apart.
  function schedule() {
    if (stopping || running || timer !== undefined) return;
    timer = setTimeout(flush, Math.max(COALESCE_MS, lastStart + LIST_GAP_MS - Date.now()));
  }
  async function flush() {
    timer = undefined;
    running = true;
    requested = false;
    lastStart = Date.now();
    await load();
    reloadDuration.add(Date.now() - lastStart);
    running = false;
    poll();
    if (requested) schedule();
  }
  function request() {
    requested = true;
    schedule();
  }
  // Safety polling, restarted after every reload.
  function poll() {
    clearTimeout(pollTimer);
    if (!stopping) pollTimer = setTimeout(request, connected ? POLL_CONNECTED_MS : POLL_OFFLINE_MS);
  }

  function received(ticketId) {
    const j = data.probes.indexOf(ticketId);
    if (j < 0) return;
    const now = Date.now();
    const latest = Math.floor((now - data.t0) / PROBE_MS);
    const n = latest - ((((latest - j) % PROBES) + PROBES) % PROBES);
    if (n < 0 || n >= SLOTS || seen[n]) return;
    seen[n] = true;
    eventLatency.add(now - (data.t0 + n * PROBE_MS));
  }

  function connect() {
    socket = new WebSocket(`${BASE.replace(/^http/, 'ws')}/api/ws`, null, {
      headers: { Cookie: data.cookie, Origin: BASE },
      tags: { name: 'WS /api/ws' },
    });
    socket.onmessage = (e) => {
      const event = JSON.parse(e.data);
      events.add(1);
      if (event.type === 'ready') {
        attempts = 0;
        connected = true;
        poll();
      } else if (event.type === 'ticket.changed') received(event.ticketId);
      request();
    };
    socket.onerror = () => {};
    socket.onclose = (e) => {
      if (stopping) return;
      connected = false;
      closedByServer.add(1, { code: String(e.code) });
      poll();
      retryTimer = setTimeout(connect, Math.min(1000 * 2 ** attempts++, 30000) + Math.random() * 1000);
    };
  }

  // First page load.
  get('/api/auth/me', ME);
  load();
  connect();
  poll();

  setTimeout(() => {
    stopping = true;
    for (const t of [timer, pollTimer, retryTimer]) clearTimeout(t);
    socket.close();
    for (const delivered of seen) eventDelivered.add(delivered);
  }, end - Date.now());
}

export const handleSummary = summary('inbox-open');
