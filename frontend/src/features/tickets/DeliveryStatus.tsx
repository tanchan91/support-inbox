import { Check, CircleAlert, Clock, Unplug } from 'lucide-react'
import type { Message } from '@/api/types'
import { Button } from '@/components/ui/button'
import { useRetryMessage } from './queries'

const FAILURE_REASONS = {
  rejected: 'Địa chỉ nhận từ chối thư',
  unreachable: 'Không kết nối được máy chủ thư',
}

const QUIET = {
  pending: { icon: Clock, text: 'Đang gửi…' },
  sent: { icon: Check, text: 'Đã gửi' },
  unsupported: { icon: Unplug, text: 'Chưa gửi ra ngoài: kênh này chưa được kết nối' },
}

// The line under an outbound bubble. Every status has its own icon and words, not only a color.
export function DeliveryStatus({ message }: { message: Message }) {
  const { status, error } = message.delivery!
  if (status === 'failed') {
    return <FailedDelivery message={message} reason={error && FAILURE_REASONS[error]} />
  }

  const { icon: Icon, text } = QUIET[status]
  return (
    <p className="flex items-center gap-1 text-right text-xs text-muted-foreground">
      <Icon className="size-3.5 shrink-0" aria-hidden="true" />
      {text}
    </p>
  )
}

function FailedDelivery({ message, reason }: { message: Message; reason: string | undefined }) {
  const { retry, isRetrying } = useRetryMessage(message.ticketId, message.id)
  return (
    <div className="flex flex-col items-end gap-1 text-right text-xs text-destructive">
      {/* Inline icon, so it stays next to the first word when the text wraps. */}
      <p>
        <CircleAlert className="mr-1 inline size-3.5 align-text-bottom" aria-hidden="true" />
        Gửi không thành công{reason && `. ${reason}`}
      </p>
      <Button className="text-foreground" disabled={isRetrying} onClick={retry}>
        Gửi lại
      </Button>
    </div>
  )
}
