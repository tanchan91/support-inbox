import { useState } from 'react'
import { NavLink } from 'react-router'
import type { TicketStatus } from '../../api/types'
import { ErrorNotice } from '../ErrorNotice'
import { formatTime, STATUS_LABELS } from './format'
import { useTicketList } from './queries'

const FILTERS: { value: TicketStatus | null; label: string }[] = [
  { value: null, label: 'Tất cả' },
  { value: 'open', label: STATUS_LABELS.open },
  { value: 'pending', label: STATUS_LABELS.pending },
  { value: 'closed', label: STATUS_LABELS.closed },
]

export function TicketList() {
  const [status, setStatus] = useState<TicketStatus | null>(null)
  const list = useTicketList(status)
  const tickets = list.data?.pages.flatMap((page) => page.tickets)

  return (
    <nav className="list-pane" aria-label="Danh sách ticket">
      <div className="filters" role="group" aria-label="Lọc theo trạng thái">
        {FILTERS.map((filter) => (
          <button
            key={filter.label}
            type="button"
            aria-pressed={status === filter.value}
            onClick={() => setStatus(filter.value)}
          >
            {filter.label}
          </button>
        ))}
      </div>

      <div className="scroll">
        {list.isPending && <p className="state">Đang tải…</p>}
        {list.isError && !list.isFetchNextPageError && (
          <ErrorNotice error={list.error} onRetry={() => list.refetch()} />
        )}
        {tickets?.length === 0 && <p className="state">Không có ticket nào.</p>}

        <ul className="tickets">
          {tickets?.map((ticket) => (
            <li key={ticket.id}>
              <NavLink to={`/tickets/${ticket.id}`}>
                <span className="row">
                  <strong>{ticket.customerName}</strong>
                  <time dateTime={ticket.lastMessageAt}>{formatTime(ticket.lastMessageAt)}</time>
                </span>
                <span className="subject">{ticket.subject}</span>
                <span className="row">
                  <span className="preview">{ticket.lastMessagePreview}</span>
                  <span className={`status ${ticket.status}`}>{STATUS_LABELS[ticket.status]}</span>
                </span>
              </NavLink>
            </li>
          ))}
        </ul>

        {list.isFetchNextPageError && (
          <ErrorNotice error={list.error} onRetry={() => list.fetchNextPage()} />
        )}
        {list.hasNextPage && (
          <button
            type="button"
            className="load-more"
            disabled={list.isFetchingNextPage}
            onClick={() => list.fetchNextPage()}
          >
            {list.isFetchingNextPage ? 'Đang tải…' : 'Tải thêm'}
          </button>
        )}
      </div>
    </nav>
  )
}
