import { useEffect, useRef } from 'react'
import { Link } from 'react-router'
import type { Ticket } from '@/api/types'
import { Avatar } from '@/components/ui/avatar'
import { cn } from '@/lib/cn'
import { formatFull, formatRelative } from '@/lib/time'
import { useDrafts } from './drafts'
import { ChannelLabel } from './ChannelLabel'
import { TOPIC_LABELS } from './labels'
import { StatusBadge } from './StatusBadge'
import { UrgentBadge } from './UrgentBadge'

type Props = {
  ticket: Ticket
  search: string
  isSelected: boolean
  showStatus: boolean
  now: number
}

export function TicketRow({ ticket, search, isSelected, showStatus, now }: Props) {
  const { drafts } = useDrafts()
  const draft = drafts[ticket.id]?.body.trim()
  const needsReply = ticket.status === 'open'
  const ref = useRef<HTMLAnchorElement>(null)

  // When switching tickets with J/K, the selected row must stay in view.
  useEffect(() => {
    if (isSelected) ref.current?.scrollIntoView?.({ block: 'nearest' })
  }, [isSelected])

  return (
    <li className="border-b">
      <Link
        ref={ref}
        to={{ pathname: `/tickets/${ticket.id}`, search }}
        aria-current={isSelected ? 'page' : undefined}
        className={cn(
          'relative flex gap-3 px-4 py-3 transition-colors duration-150 -outline-offset-2 hover:bg-surface active:bg-accent',
          isSelected &&
            'bg-accent before:absolute before:inset-y-0 before:left-0 before:w-0.5 before:bg-primary hover:bg-accent',
        )}
      >
        <Avatar name={ticket.customerName} customerEmail={ticket.customerEmail} className="mt-0.5" />
        <span className="min-w-0 flex-1">
          <span className="flex items-baseline gap-2">
            <span className={cn('min-w-0 flex-1 truncate', needsReply ? 'font-semibold' : 'font-medium')}>
              {ticket.customerName}
            </span>
            <time
              dateTime={ticket.lastMessageAt}
              title={formatFull(ticket.lastMessageAt)}
              className="shrink-0 text-xs text-muted-foreground tabular-nums"
            >
              {formatRelative(ticket.lastMessageAt, now)}
            </time>
          </span>
          <span className="flex items-center gap-2">
            <span className="min-w-0 flex-1 truncate">{ticket.subject}</span>
            <UrgentBadge ticket={ticket} />
            {showStatus && <StatusBadge status={ticket.status} />}
          </span>
          <span className="flex items-baseline gap-2 text-xs text-muted-foreground">
            <span className="min-w-0 flex-1 truncate">
              {draft ? (
                <>
                  <span className="font-medium text-primary">Bản nháp: </span>
                  {draft}
                </>
              ) : (
                ticket.lastMessagePreview
              )}
            </span>
            {ticket.topic && <span className="max-w-28 shrink-0 truncate">{TOPIC_LABELS[ticket.topic]}</span>}
            <ChannelLabel channel={ticket.channel} className="shrink-0 self-center" labelClassName="sr-only" />
          </span>
        </span>
      </Link>
    </li>
  )
}
