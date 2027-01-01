import { CircleAlert, Clock, Lock } from 'lucide-react'
import { useRef } from 'react'
import { ErrorNotice } from '@/components/ErrorNotice'
import { NewMessagesButton } from '@/components/NewMessagesButton'
import { Avatar } from '@/components/ui/avatar'
import { Button } from '@/components/ui/button'
import { usePollInterval } from '@/features/realtime/polling'
import { groupMessages } from '@/features/tickets/groupMessages'
import { MessageBody } from '@/features/tickets/MessageBody'
import { useNow } from '@/hooks/useNow'
import { useStickToBottom } from '@/hooks/useStickToBottom'
import { cn } from '@/lib/cn'
import { formatClock, formatFull } from '@/lib/time'
import type { Chat } from './api'
import { Composer } from './Composer'
import { buildTimeline, type TimelineItem } from './timeline'
import { useChat, type Outbox } from './useChat'

export function Conversation({ chat, outbox }: { chat: Chat; outbox: Outbox }) {
  // Polls here, inside the realtime provider, so the interval follows the connection state.
  const { error, refetch } = useChat(usePollInterval())
  const now = useNow()
  const inputRef = useRef<HTMLTextAreaElement>(null)
  const items = buildTimeline(chat.messages, outbox.pending, chat.customer.name)
  const { scrollRef, handleScroll, scrollToBottom, follow, hasNew } = useStickToBottom({
    latestId: chat.messages.findLast((message) => message.from === 'agent')?.id,
    layoutKey: items.map((item) => `${item.key}:${item.pending?.error ?? ''}`).join(),
  })

  function send() {
    follow()
    outbox.send()
  }

  function resend(item: TimelineItem) {
    // The button disappears, so move focus somewhere useful first.
    inputRef.current?.focus()
    outbox.resend(item.key, item.body)
  }

  return (
    <>
      {error && (
        <div className="shrink-0 border-b bg-accent px-4 py-1 text-xs">
          <ErrorNotice error={error} onRetry={() => refetch()} />
        </div>
      )}
      <div className="relative flex min-h-0 flex-1 flex-col">
        <div
          ref={scrollRef}
          onScroll={handleScroll}
          tabIndex={0}
          className="min-h-0 flex-1 overflow-y-auto px-3 py-4 -outline-offset-2"
        >
          <div role="log" aria-label="Tin nhắn" className="mx-auto max-w-[640px] space-y-4">
            {items.length === 0 && (
              <p className="px-4 py-8 text-center wrap-anywhere text-muted-foreground">
                Chào {chat.customer.name}, bạn cần chúng tôi giúp gì?
              </p>
            )}
            {groupMessages(items, now).map(({ day, groups }) => (
              <section key={day} className="space-y-4">
                <h2 className="text-center text-xs font-medium text-muted-foreground">{day}</h2>
                {groups.map((group) => (
                  <Group key={group[0].key} items={group} onResend={resend} />
                ))}
              </section>
            ))}
            {chat.closed && outbox.pending.length === 0 && (
              <p className="flex items-start justify-center gap-2 border-t pt-4 text-center text-xs text-muted-foreground">
                <Lock className="mt-0.5 size-3.5 shrink-0" aria-hidden="true" />
                Cuộc trò chuyện đã được đóng. Gửi tin mới để mở cuộc trò chuyện khác.
              </p>
            )}
          </div>
        </div>
        {hasNew && <NewMessagesButton onClick={scrollToBottom} />}
      </div>
      <Composer ref={inputRef} value={outbox.draft} onChange={outbox.setDraft} onSend={send} />
    </>
  )
}

function Group({ items, onResend }: { items: TimelineItem[]; onResend: (item: TimelineItem) => void }) {
  const first = items[0]
  const isOwn = first.direction === 'outbound'
  return (
    <div className={cn('flex gap-2', isOwn && 'justify-end')}>
      {!isOwn && <Avatar name={first.authorName} className="mt-5 size-7" />}
      <div className={cn('flex min-w-0 flex-1 flex-col gap-1', isOwn ? 'items-end' : 'items-start')}>
        <p className="flex max-w-full items-baseline gap-2 text-xs">
          <span className="min-w-0 truncate font-medium">{isOwn ? 'Bạn' : first.authorName}</span>
          <time dateTime={first.createdAt} title={formatFull(first.createdAt)} className="text-muted-foreground tabular-nums">
            {formatClock(first.createdAt)}
          </time>
        </p>
        {items.map((item) => (
          <div key={item.key} className={cn('flex max-w-[85%] flex-col gap-1', isOwn ? 'items-end' : 'items-start')}>
            <p
              className={cn(
                'max-w-full rounded-lg border px-3 py-2 leading-[1.55] wrap-anywhere whitespace-pre-wrap',
                isOwn ? 'border-transparent bg-primary-soft' : 'bg-background',
              )}
            >
              <MessageBody body={item.body} />
            </p>
            {item.pending && !item.pending.error && (
              <p className="flex items-center gap-1 text-xs text-muted-foreground">
                <Clock className="size-3.5" aria-hidden="true" />
                Đang gửi…
              </p>
            )}
            {item.pending?.error && (
              <div className="flex flex-col items-end gap-1 text-right text-xs text-destructive">
                {/* Inline icon, so it stays next to the first word when the text wraps. */}
                <p>
                  <CircleAlert className="mr-1 inline size-3.5 align-text-bottom" aria-hidden="true" />
                  Chưa gửi được. {item.pending.error}
                </p>
                <Button className="text-foreground" onClick={() => onResend(item)}>
                  Gửi lại
                </Button>
              </div>
            )}
          </div>
        ))}
      </div>
    </div>
  )
}
