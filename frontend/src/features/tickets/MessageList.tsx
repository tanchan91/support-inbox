import { MessageSquare } from 'lucide-react'
import { Fragment, useState } from 'react'
import type { Message } from '@/api/types'
import { EmptyState } from '@/components/EmptyState'
import { ErrorNotice } from '@/components/ErrorNotice'
import { NewMessagesButton } from '@/components/NewMessagesButton'
import { Avatar } from '@/components/ui/avatar'
import { Skeleton } from '@/components/ui/skeleton'
import { useNow } from '@/hooks/useNow'
import { useStickToBottom } from '@/hooks/useStickToBottom'
import { cn } from '@/lib/cn'
import { formatClock, formatFull } from '@/lib/time'
import { deliveryToShow } from './delivery'
import { DeliveryStatus } from './DeliveryStatus'
import { groupMessages } from './groupMessages'
import { MessageBody } from './MessageBody'
import { useMessages } from './queries'

export function MessageList({ ticketId, customerEmail }: { ticketId: number; customerEmail: string }) {
  const messages = useMessages(ticketId)
  const now = useNow()
  const last = messages.data?.at(-1)
  const newestOutboundId = messages.data?.findLast((message) => message.direction === 'outbound')?.id
  const { scrollRef, handleScroll, scrollToBottom, hasNew } = useStickToBottom({
    latestId: last?.id,
    latestIsOwn: last?.direction === 'outbound',
    layoutKey: messages.data?.map((message) => message.delivery?.status).join() ?? '',
  })
  // Messages that already exist when the ticket opens appear at once; only messages that arrive later get an animation.
  const [initialIds, setInitialIds] = useState<Set<string> | null>(null)
  if (initialIds === null && messages.data) {
    setInitialIds(new Set(messages.data.map((message) => message.id)))
  }

  return (
    <div className="relative flex min-h-0 flex-1 flex-col">
      <div
        ref={scrollRef}
        onScroll={handleScroll}
        tabIndex={0}
        className="min-h-0 flex-1 overflow-y-auto px-2 py-4 -outline-offset-2 [scrollbar-gutter:stable_both-edges] md:px-4"
      >
        {messages.isPending && <MessagesSkeleton />}
        {messages.isError && !messages.data && (
          <ErrorNotice error={messages.error} onRetry={() => messages.refetch()} />
        )}
        {messages.data?.length === 0 && <EmptyState icon={MessageSquare} title="Chưa có tin nhắn" />}
        {messages.data && (
          // role="log": screen readers automatically read new messages as they are added.
          <div role="log" aria-label="Tin nhắn" className="mx-auto max-w-[760px] space-y-4">
            {groupMessages(messages.data, now).map(({ day, groups }) => (
              <section key={day} className="space-y-4">
                <h3 className="flex items-center gap-3 text-xs font-medium text-muted-foreground before:h-px before:flex-1 before:bg-border after:h-px after:flex-1 after:bg-border">
                  {day}
                </h3>
                {groups.map((group) => (
                  <MessageGroup
                    key={group[0].id}
                    messages={group}
                    customerEmail={customerEmail}
                    initialIds={initialIds}
                    newestOutboundId={newestOutboundId}
                  />
                ))}
              </section>
            ))}
          </div>
        )}
      </div>
      {hasNew && <NewMessagesButton onClick={scrollToBottom} />}
    </div>
  )
}

type GroupProps = {
  messages: Message[]
  customerEmail: string
  initialIds: Set<string> | null
  newestOutboundId: string | undefined
}

function MessageGroup({ messages, customerEmail, initialIds, newestOutboundId }: GroupProps) {
  const first = messages[0]
  const isOwn = first.direction === 'outbound'
  return (
    <div className="flex flex-col gap-1">
      <p className={cn('flex min-w-0 items-baseline gap-2 text-xs', isOwn ? 'justify-end' : 'pl-9')}>
        <span className="min-w-0 truncate font-medium">{first.authorName}</span>
        <span className="sr-only">{isOwn ? 'Nhân viên' : 'Khách hàng'}</span>
        <time
          dateTime={first.createdAt}
          title={formatFull(first.createdAt)}
          className="shrink-0 text-muted-foreground tabular-nums"
        >
          {formatClock(first.createdAt)}
        </time>
      </p>
      <div className="flex items-start gap-2">
        {!isOwn && <Avatar name={first.authorName} customerEmail={customerEmail} className="mt-1 size-7" />}
        <div className={cn('flex min-w-0 flex-1 flex-col gap-1', isOwn ? 'items-end' : 'items-start')}>
          {messages.map((message, index) => (
            <Fragment key={message.id}>
              <p
                title={formatFull(message.createdAt)}
                className={cn(
                  'max-w-[min(65ch,100%)] rounded-lg border px-3 py-2 leading-[1.55] wrap-anywhere whitespace-pre-wrap',
                  isOwn ? 'max-w-[min(65ch,calc(100%-36px))] border-transparent bg-primary-soft' : 'bg-background',
                  // Sharper corner on the speaker's side, only on the first message of a group.
                  index === 0 && (isOwn ? 'rounded-tr-xs' : 'rounded-tl-xs'),
                  initialIds && !initialIds.has(message.id) && 'animate-rise',
                )}
              >
                <MessageBody body={message.body} />
              </p>
              {deliveryToShow(message, messages, newestOutboundId) && <DeliveryStatus message={message} />}
            </Fragment>
          ))}
        </div>
      </div>
    </div>
  )
}

function MessagesSkeleton() {
  return (
    <div role="status" className="mx-auto max-w-[760px] space-y-4">
      <span className="sr-only">Đang tải tin nhắn…</span>
      <Skeleton className="h-14 w-3/5" />
      <Skeleton className="ml-auto h-10 w-2/5" />
      <Skeleton className="h-20 w-1/2" />
    </div>
  )
}
