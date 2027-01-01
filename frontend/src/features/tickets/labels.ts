import type { TicketStatus } from '@/api/types'

export const STATUS_LABELS: Record<TicketStatus, string> = {
  open: 'Cần trả lời',
  pending: 'Chờ khách',
  closed: 'Đã đóng',
}

