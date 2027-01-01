import type { TicketStatus, Topic } from '@/api/types'

export const STATUS_LABELS: Record<TicketStatus, string> = {
  open: 'Cần trả lời',
  pending: 'Chờ khách',
  closed: 'Đã đóng',
}

// Key order is the order of the menus, following the table in docs/ai.md.
export const TOPIC_LABELS: Record<Topic, string> = {
  shipping: 'Giao hàng',
  returns: 'Đổi trả',
  warranty: 'Bảo hành',
  payment: 'Thanh toán',
  product: 'Sản phẩm',
  custom_order: 'Đặt riêng, mua sỉ',
  account: 'Tài khoản',
  other: 'Khác',
}

export const TOPICS = Object.keys(TOPIC_LABELS) as Topic[]

export const NO_TOPIC_LABEL = 'Chưa phân loại'
