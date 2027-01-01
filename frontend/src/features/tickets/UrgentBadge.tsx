import { Zap } from 'lucide-react'
import type { Ticket } from '@/api/types'
import { cn } from '@/lib/cn'

// Inverted colours rather than a new one: amber already means "needs a reply" and red means an error.
export function UrgentBadge({ ticket }: { ticket: Pick<Ticket, 'urgent' | 'status'> }) {
  if (!ticket.urgent) return null
  return (
    <span
      className={cn(
        'inline-flex h-5 shrink-0 items-center gap-1 rounded px-1.5 text-xs font-medium whitespace-nowrap',
        // A closed ticket has nothing left to do, so its badge steps back.
        ticket.status === 'closed' ? 'border text-muted-foreground' : 'bg-foreground text-background',
      )}
    >
      <Zap className="size-3" aria-hidden="true" />
      Gấp
    </span>
  )
}
