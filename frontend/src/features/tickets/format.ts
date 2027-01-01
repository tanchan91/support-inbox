import type { TicketStatus } from '../../api/types'

export const STATUS_LABELS: Record<TicketStatus, string> = {
  open: 'Đang mở',
  pending: 'Chờ khách',
  closed: 'Đã đóng',
}

const dateTime = new Intl.DateTimeFormat('vi-VN', {
  day: '2-digit',
  month: '2-digit',
  hour: '2-digit',
  minute: '2-digit',
})

export const formatTime = (iso: string) => dateTime.format(new Date(iso))
