import { ArrowDown, MessageSquare } from 'lucide-react'
import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import type { Message } from '@/api/types'
import { EmptyState } from '@/components/EmptyState'
import { ErrorNotice } from '@/components/ErrorNotice'
import { Avatar } from '@/components/ui/avatar'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { useNow } from '@/hooks/useNow'
import { cn } from '@/lib/cn'
import { formatClock, formatFull } from '@/lib/time'
import { groupMessages } from './groupMessages'
import { MessageBody } from './MessageBody'
import { useMessages } from './queries'

// Being within this distance of the bottom still counts as reading the latest message.
const NEAR_BOTTOM_PX = 48

export function MessageList({ ticketId, customerEmail }: { ticketId: number; customerEmail: string }) {
  const messages = useMessages(ticketId)
  const now = useNow()
  const scrollRef = useRef<HTMLDivElement>(null)
  const atBottomRef = useRef(true)
  const last = messages.data?.at(-1)
  const lastId = last?.id
  const lastIsOwn = last?.direction === 'outbound'
  // id of the last message when the user scrolled up to read older messages; null while at the bottom.
  const [leftAt, setLeftAt] = useState<string | null>(null)
  const hasNew = leftAt !== null && lastId !== leftAt
  // Messages that already exist when the ticket opens appear at once; only messages that arrive later get an animation.
  const [initialIds, setInitialIds] = useState<Set<string> | null>(null)
  if (initialIds === null && messages.data) {
    setInitialIds(new Set(messages.data.map((message) => message.id)))
  }

  function scrollToBottom() {
    const element = scrollRef.current
    if (element) element.scrollTop = element.scrollHeight
  }

  // Opening a ticket scrolls to the bottom. While reading older messages, do not scroll, unless the user just sent one.
  useLayoutEffect(() => {
    if (atBottomRef.current || lastIsOwn) scrollToBottom()
  }, [lastId, lastIsOwn])

  // A taller compose box shrinks the message area, so keep the last message in view.
  useEffect(() => {
    if (typeof ResizeObserver === 'undefined') return
    const observer = new ResizeObserver(() => {
      if (atBottomRef.current) scrollToBottom()
    })
    observer.observe(scrollRef.current!)
    return () => observer.disconnect()
  }, [])

  function handleScroll() {
    const element = scrollRef.current!
    const distance = element.scrollHeight - element.scrollTop - element.clientHeight
    atBottomRef.current = distance < NEAR_BOTTOM_PX
    if (atBottomRef.current) setLeftAt(null)
    else setLeftAt((old) => old ?? lastId ?? null)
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
                  />
                ))}
              </section>
            ))}
          </div>
        )}
      </div>
      {hasNew && (
        <Button
          className="absolute bottom-3 left-1/2 -translate-x-1/2 animate-rise rounded-full shadow-md"
          onClick={scrollToBottom}
        >
          <ArrowDown className="size-4" aria-hidden="true" />
          Tin mới
        </Button>
      )}
    </div>
  )
}

type GroupProps = { messages: Message[]; customerEmail: string; initialIds: Set<string> | null }

function MessageGroup({ messages, customerEmail, initialIds }: GroupProps) {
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
            <p
              key={message.id}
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
