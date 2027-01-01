import { CircleCheck, Clock3 } from 'lucide-react'
import type { TicketStatus } from '@/api/types'
import { cn } from '@/lib/cn'
import { STATUS_LABELS } from './labels'

// Each status differs in both shape and text, not only in color.
export function StatusBadge({ status }: { status: TicketStatus }) {
  return (
    <span
      className={cn(
        'inline-flex h-5 shrink-0 items-center gap-1 rounded px-1.5 text-xs font-medium whitespace-nowrap',
        status === 'open' && 'bg-waiting-soft text-waiting',
        status === 'pending' && 'border text-foreground',
        status === 'closed' && 'bg-accent text-muted-foreground',
      )}
    >
      {status === 'open' && <span className="size-1.5 rounded-full bg-waiting" aria-hidden="true" />}
      {status === 'pending' && <Clock3 className="size-3" aria-hidden="true" />}
      {status === 'closed' && <CircleCheck className="size-3" aria-hidden="true" />}
      {STATUS_LABELS[status]}
    </span>
  )
}
