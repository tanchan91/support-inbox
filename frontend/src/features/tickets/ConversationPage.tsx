import { ArrowLeft, CircleCheck, Lock, RotateCcw, SearchX } from 'lucide-react'
import type { ReactNode } from 'react'
import { Link, useParams } from 'react-router'
import { ApiError } from '@/api/client'
import type { Ticket } from '@/api/types'
import { EmptyState } from '@/components/EmptyState'
import { ErrorNotice } from '@/components/ErrorNotice'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { useNow } from '@/hooks/useNow'
import { cn } from '@/lib/cn'
import { ChannelLabel } from './ChannelLabel'
import { CustomerPanelColumn, CustomerPanelToggle, useCustomerPanel } from './CustomerPanel'
import { useInboxParams } from './inboxParams'
import { MessageList } from './MessageList'
import { useMessages, useSetStatus, useTicket } from './queries'
import { ReplyBox } from './ReplyBox'
import { StatusBadge } from './StatusBadge'
import { waitingLabel } from './waiting'

export function ConversationPage() {
  const { ticketId } = useParams()
  const id = Number(ticketId)

  if (!Number.isSafeInteger(id) || id <= 0) return <NotFound />
  // key: when the ticket changes, recreate the component so no error or state from the previous ticket carries over.
  return <Conversation key={id} ticketId={id} />
}

function Main({ children }: { children: ReactNode }) {
  return (
    <main id="main" tabIndex={-1} className="flex min-h-0 min-w-0 flex-1 flex-col bg-surface outline-none">
      {children}
    </main>
  )
}

function BackLink() {
  const { search } = useInboxParams()
  return (
    <Link
      to={{ pathname: '/', search }}
      aria-label="Về danh sách"
      className="flex size-10 shrink-0 items-center justify-center rounded-md text-muted-foreground hover:bg-accent md:hidden"
    >
      <ArrowLeft className="size-5" aria-hidden="true" />
    </Link>
  )
}

function NotFound() {
  const { search } = useInboxParams()
  return (
    <Main>
      <div className="flex flex-1 items-center justify-center">
        <EmptyState icon={SearchX} title="Không tìm thấy ticket">
          <p>Ticket không tồn tại hoặc đường dẫn không đúng.</p>
          <Link
            to={{ pathname: '/', search }}
            className="inline-block py-3 font-medium text-primary underline underline-offset-4"
          >
            Về danh sách
          </Link>
        </EmptyState>
      </div>
    </Main>
  )
}

// Line below the title: status, customer, channel and how long the customer has been waiting.
function TicketMeta({ ticket }: { ticket: Ticket }) {
  const messages = useMessages(ticket.id).data
  const now = useNow()
  const waiting = ticket.status === 'open' ? waitingLabel(messages, now) : null
  const dot = <span aria-hidden="true">·</span>

  return (
    <p className="mt-0.5 flex min-w-0 items-center gap-1.5 text-xs whitespace-nowrap text-muted-foreground">
      {/* On a narrow header that already shows "waiting", the status label is redundant, so it gives way to the customer name. */}
      <span className={cn('flex items-center gap-1.5', waiting && '@max-md:sr-only')}>
        <StatusBadge status={ticket.status} />
        {dot}
      </span>
      <span className="truncate">{ticket.customerName}</span>
      {dot}
      {/* On a narrow header the channel is only an icon; the text is still read by screen readers. */}
      <ChannelLabel channel={ticket.channel} className="shrink-0" labelClassName="@max-xl:sr-only" />
      {waiting && (
        <>
          {dot}
          <span className="shrink-0 font-medium text-waiting tabular-nums">{waiting}</span>
        </>
      )}
    </p>
  )
}

function Conversation({ ticketId }: { ticketId: number }) {
  const query = useTicket(ticketId)
  const setStatus = useSetStatus(ticketId)
  const panel = useCustomerPanel()
  const ticket = query.data

  if (query.error instanceof ApiError && query.error.status === 404 && !ticket) return <NotFound />

  if (!ticket) {
    return (
      <Main>
        <header className="flex h-14 shrink-0 items-center gap-2 border-b bg-background px-2 md:px-6">
          <BackLink />
          {query.isPending && <Skeleton className="h-4 w-1/2" />}
        </header>
        {query.isError && (
          <div className="flex flex-1 items-center justify-center p-6">
            <ErrorNotice className="max-w-md" error={query.error} onRetry={() => query.refetch()} />
          </div>
        )}
      </Main>
    )
  }

  const isClosed = ticket.status === 'closed'

  return (
    <>
      <Main>
        <header className="@container flex h-14 shrink-0 items-center gap-2 border-b bg-background px-2 md:pr-3 md:pl-6">
          <BackLink />
          <div className="min-w-0 flex-1">
            <h2 className="truncate text-base leading-5 font-semibold" title={ticket.subject}>
              {ticket.subject}
            </h2>
            <TicketMeta ticket={ticket} />
          </div>
          <Button
            disabled={setStatus.isPending}
            title={isClosed ? 'Mở lại' : 'Đóng ticket'}
            className="@max-lg:w-8 @max-lg:px-0 max-md:@max-lg:w-10"
            onClick={() => setStatus.mutate(isClosed ? 'open' : 'closed')}
          >
            {isClosed ? (
              <RotateCcw className="size-4" aria-hidden="true" />
            ) : (
              <CircleCheck className="size-4" aria-hidden="true" />
            )}
            <span className="@max-lg:sr-only">{isClosed ? 'Mở lại' : 'Đóng ticket'}</span>
          </Button>
          <CustomerPanelToggle panel={panel} ticket={ticket} />
        </header>

        <MessageList ticketId={ticketId} customerEmail={ticket.customerEmail} />

        {isClosed ? (
          <p className="flex shrink-0 items-center justify-center gap-2 border-t bg-background px-4 py-4 text-center text-muted-foreground">
            <Lock className="size-4 shrink-0" aria-hidden="true" />
            Ticket đã đóng nên không thể trả lời. Hãy mở lại để tiếp tục trao đổi.
          </p>
        ) : (
          <ReplyBox ticketId={ticketId} isOpen={ticket.status === 'open'} />
        )}
      </Main>
      <CustomerPanelColumn panel={panel} ticket={ticket} />
    </>
  )
}
