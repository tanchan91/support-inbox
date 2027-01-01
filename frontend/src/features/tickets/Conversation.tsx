import { Link, useParams } from 'react-router'
import { ErrorNotice } from '../ErrorNotice'
import { STATUS_LABELS } from './format'
import { MessageList } from './MessageList'
import { useSetStatus, useTicket } from './queries'
import { ReplyBox } from './ReplyBox'

export function ConversationPage() {
  const { ticketId } = useParams()
  const id = Number(ticketId)

  if (!Number.isSafeInteger(id) || id <= 0) {
    return (
      <>
        <BackLink />
        <p className="state">Mã ticket không hợp lệ.</p>
      </>
    )
  }
  // key: đổi ticket thì tạo lại component, không mang lỗi hay trạng thái của ticket trước sang.
  return <Conversation key={id} ticketId={id} />
}

function BackLink() {
  return (
    <Link to="/" className="back">
      ← Danh sách
    </Link>
  )
}

function Conversation({ ticketId }: { ticketId: number }) {
  const query = useTicket(ticketId)
  const setStatus = useSetStatus(ticketId)
  const ticket = query.data

  if (!ticket) {
    return (
      <>
        <BackLink />
        {query.isError ? (
          <ErrorNotice error={query.error} onRetry={() => query.refetch()} />
        ) : (
          <p className="state">Đang tải…</p>
        )}
      </>
    )
  }

  const isClosed = ticket.status === 'closed'

  return (
    <>
      <BackLink />
      <header className="conversation-header">
        <div>
          <h2>{ticket.subject}</h2>
          <p>
            {ticket.customerName} · {ticket.customerEmail}
          </p>
        </div>
        <span className={`status ${ticket.status}`}>{STATUS_LABELS[ticket.status]}</span>
        <button
          type="button"
          disabled={setStatus.isPending}
          onClick={() => setStatus.mutate(isClosed ? 'open' : 'closed')}
        >
          {isClosed ? 'Mở lại' : 'Đóng ticket'}
        </button>
      </header>
      {setStatus.error && <ErrorNotice error={setStatus.error} />}
      {query.isError && <ErrorNotice error={query.error} onRetry={() => query.refetch()} />}

      <MessageList ticketId={ticketId} />

      {isClosed ? (
        <p className="closed-note">Ticket đã đóng nên không thể trả lời. Hãy mở lại để tiếp tục trao đổi.</p>
      ) : (
        <ReplyBox ticketId={ticketId} />
      )}
    </>
  )
}
