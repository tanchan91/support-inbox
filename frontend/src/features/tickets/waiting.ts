import type { Message } from '@/api/types'

const MINUTE = 60_000

// Khách đã chờ bao lâu: tính từ tin đầu tiên chưa ai trả lời, không phải tin cuối.
// null khi chưa có tin nhắn hoặc tin cuối là của nhân viên.
export function waitingLabel(messages: Message[] | undefined, now: number): string | null {
  if (!messages) return null
  const lastReply = messages.findLastIndex((message) => message.direction === 'outbound')
  const first = messages[lastReply + 1]
  if (!first) return null

  const minutes = Math.floor((now - Date.parse(first.createdAt)) / MINUTE)
  if (minutes < 1) return 'chờ dưới 1 phút'
  if (minutes < 60) return `chờ ${minutes} phút`
  if (minutes < 24 * 60) return `chờ ${Math.floor(minutes / 60)} giờ`
  return `chờ ${Math.floor(minutes / (24 * 60))} ngày`
}
