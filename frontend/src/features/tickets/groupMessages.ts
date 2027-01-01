import type { Message } from '@/api/types'
import { formatDay } from '@/lib/time'

const GROUP_GAP_MS = 5 * 60_000

export type DayGroup = { day: string; groups: Message[][] }

// Chia theo ngày; trong ngày, tin liên tiếp của cùng người cách nhau không quá 5 phút thành một nhóm.
export function groupMessages(messages: Message[], now: number): DayGroup[] {
  const days: DayGroup[] = []
  for (const message of messages) {
    const day = formatDay(message.createdAt, now)
    let current = days.at(-1)
    if (current?.day !== day) {
      current = { day, groups: [] }
      days.push(current)
    }
    const group = current.groups.at(-1)
    const previous = group?.at(-1)
    const sameRun =
      previous &&
      previous.direction === message.direction &&
      previous.authorName === message.authorName &&
      Date.parse(message.createdAt) - Date.parse(previous.createdAt) <= GROUP_GAP_MS
    if (sameRun) group!.push(message)
    else current.groups.push([message])
  }
  return days
}
