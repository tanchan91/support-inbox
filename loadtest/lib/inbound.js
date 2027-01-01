import http from 'k6/http';
import exec from 'k6/execution';
import { Counter } from 'k6/metrics';
import { BASE, named, RUN } from './common.js';
import { channelOf, DOMAIN, QUIET_CHANNELS } from './shape.js';

export const INBOUND = 'POST /api/inbound/messages';

// verify.mjs compares these with what is stored.
const accepted = new Counter('messages_accepted');
const failed = new Counter('messages_failed');

// Share of messages sent by a seeded customer who still has an active ticket, so they
// join it. The others come from a new address and open a ticket.
const JOIN_RATIO = Number(__ENV.JOIN_RATIO || 0.5);
const TICKETS = Number(__ENV.TICKETS || 50000);

function activeCustomer() {
  for (;;) {
    // Tickets 20k+r with r in 0..3 are the open and pending ones, see shape.js.
    const i = 20 * Math.floor(Math.random() * (TICKETS / 20)) + Math.floor(Math.random() * 4);
    if (i > 0 && channelOf(i) !== 'email') return { channel: channelOf(i), email: `seed${i}@${DOMAIN}` };
  }
}

// id is unique within the run. Returns whether intake accepted the message.
export function send(id, customer, body, name = INBOUND) {
  const externalId = `lt-${RUN}-${id}`;
  const res = http.post(
    `${BASE}/api/inbound/messages`,
    JSON.stringify({
      externalId,
      channel: customer.channel,
      customerEmail: customer.email,
      customerName: 'Khách tải thử',
      subject: 'Tin tải thử',
      body,
    }),
    named(name, { 'Content-Type': 'application/json', 'X-Inbound-Token': __ENV.INBOUND_TOKEN || 'local-inbound-token' }),
  );
  if (res.status === 202) {
    accepted.add(1);
    return true;
  }
  failed.add(1);
  // Goes to results/*.log: a failed request may still have been stored.
  console.log(`FAILED_ID ${externalId}`);
  return false;
}

export function sendMessage() {
  const n = exec.scenario.iterationInTest;
  const customer =
    Math.random() < JOIN_RATIO
      ? activeCustomer()
      : { channel: QUIET_CHANNELS[n % QUIET_CHANNELS.length], email: `moi-${RUN}-${n}@${DOMAIN}` };
  send(n, customer, `Tin tải thử số ${n}: shop kiểm tra giúp mình đơn hàng này với ạ.`);
}
