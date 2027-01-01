import type { Message } from '@/api/types'

const MINUTE = 60_000

// How long the customer has been waiting: counted from the first message nobody has replied to, not from the last message.
// null when there are no messages yet or every customer message has been answered.
export function waitingLabel(messages: Message[] | undefined, now: number): string | null {
  if (!messages) return null
  // A reply that failed to send never reached the customer, so they are still waiting.
  const lastReply = messages.findLastIndex(
    (message) => message.direction === 'outbound' && message.delivery?.status !== 'failed',
  )
  const first = messages.slice(lastReply + 1).find((message) => message.direction === 'inbound')
  if (!first) return null

  const minutes = Math.floor((now - Date.parse(first.createdAt)) / MINUTE)
  if (minutes < 1) return 'chờ dưới 1 phút'
  if (minutes < 60) return `chờ ${minutes} phút`
  if (minutes < 24 * 60) return `chờ ${Math.floor(minutes / 60)} giờ`
  return `chờ ${Math.floor(minutes / (24 * 60))} ngày`
}
