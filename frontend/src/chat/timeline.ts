import type { ChatMessage } from './api'
import type { PendingMessage } from './useChat'

export type TimelineItem = {
  // Stable from the optimistic bubble to the server copy, so React keeps the same element.
  key: string
  // Seen from the customer: their own messages are "outbound".
  direction: 'inbound' | 'outbound'
  authorName: string
  body: string
  createdAt: string
  pending?: PendingMessage
}

// Server messages plus our unconfirmed ones, matched by clientMessageId so nothing shows twice.
export function buildTimeline(messages: ChatMessage[], pending: PendingMessage[], customerName: string): TimelineItem[] {
  const confirmed: TimelineItem[] = messages.map((message) => ({
    key: message.clientMessageId ?? message.id,
    direction: message.from === 'customer' ? 'outbound' : 'inbound',
    authorName: message.authorName,
    body: message.body,
    createdAt: message.createdAt,
  }))
  const known = new Set(confirmed.map((item) => item.key))
  const waiting: TimelineItem[] = pending
    .filter((item) => !known.has(item.clientMessageId))
    .map((item) => ({
      key: item.clientMessageId,
      direction: 'outbound',
      authorName: customerName,
      body: item.body,
      createdAt: item.createdAt,
      pending: item,
    }))
  return [...confirmed, ...waiting]
}
