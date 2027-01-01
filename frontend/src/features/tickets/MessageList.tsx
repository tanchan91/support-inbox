import { useEffect, useRef } from 'react'
import { ErrorNotice } from '../ErrorNotice'
import { formatTime } from './format'
import { useMessages } from './queries'

export function MessageList({ ticketId }: { ticketId: number }) {
  const messages = useMessages(ticketId)
  const scrollRef = useRef<HTMLDivElement>(null)
  const lastId = messages.data?.at(-1)?.id

  // Chỉ cuộn xuống khi có tin mới, để polling không kéo người đang đọc tin cũ.
  useEffect(() => {
    const element = scrollRef.current
    if (element) element.scrollTop = element.scrollHeight
  }, [lastId])

  return (
    <div className="scroll messages" ref={scrollRef}>
      {messages.isPending && <p className="state">Đang tải tin nhắn…</p>}
      {messages.isError && <ErrorNotice error={messages.error} onRetry={() => messages.refetch()} />}
      {messages.data?.length === 0 && <p className="state">Chưa có tin nhắn.</p>}
      <ol>
        {messages.data?.map((message) => (
          <li key={message.id} className={`message ${message.direction}`}>
            <div className="meta">
              <strong>{message.authorName}</strong>
              <span>{message.direction === 'inbound' ? 'Khách hàng' : 'Nhân viên'}</span>
              <time dateTime={message.createdAt}>{formatTime(message.createdAt)}</time>
            </div>
            <p className="body">{message.body}</p>
          </li>
        ))}
      </ol>
    </div>
  )
}
