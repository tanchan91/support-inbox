// Sends customer messages at a fixed arrival rate.
// node loadtest/run.mjs inbound RATE=100 DURATION=1m [STAGES=30s:100,1m:500] [JOIN_RATIO=0.5]
import { arrivals, summary, summaryTrendStats, thresholds } from './lib/common.js';
import { INBOUND, sendMessage } from './lib/inbound.js';

export const options = {
  scenarios: { messages: arrivals('message', 50) },
  thresholds: thresholds([INBOUND], 200),
  summaryTrendStats,
};

export const message = sendMessage;
export const handleSummary = summary('inbound');
