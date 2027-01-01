// Shape of the seeded data, shared by seed.mjs (Node) and the k6 scripts.
export const CHANNELS = ['web', 'email', 'facebook', 'zalo'];

// Replies on these channels send no email.
export const QUIET_CHANNELS = ['web', 'facebook', 'zalo'];

export const DOMAIN = 'loadtest.example.com';

// Seeded ticket i (from 1): 5% open, 15% pending, 80% closed.
export function statusOf(i) {
  const r = i % 20;
  return r === 0 ? 'open' : r <= 3 ? 'pending' : 'closed';
}

export function channelOf(i) {
  return CHANNELS[Math.floor(i / 20) % CHANNELS.length];
}
