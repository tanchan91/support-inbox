import { CircleCheck, Inbox, SearchX } from 'lucide-react'
import { Link } from 'react-router'
import { EmptyState } from '@/components/EmptyState'
import { Button } from '@/components/ui/button'
import { searchForBox, useInboxParams } from './inboxParams'

function BoxLink({ box, label }: { box: 'pending' | 'all'; label: string }) {
  const { params } = useInboxParams()
  return (
    <Link to={{ search: searchForBox(params, box) }} className="inline-block py-2 font-medium text-primary underline underline-offset-4">
      {label}
    </Link>
  )
}

export function ListEmptyState() {
  const { box, q, isFiltered, clearFilters } = useInboxParams()

  // A filter can hide everything in any box, so it is named before any other reason.
  if (isFiltered) {
    return (
      <EmptyState icon={SearchX} title="Không có ticket khớp bộ lọc">
        <p>
          {q.trim()
            ? `Bộ lọc đang bật, nên không có ticket nào khớp “${q.trim()}” được hiện ra.`
            : 'Bộ lọc đang bật, nên không có ticket nào được hiện ra.'}
        </p>
        <Button className="mt-3 text-sm text-foreground" onClick={clearFilters}>
          Bỏ lọc
        </Button>
        {q.trim() && box !== 'all' && (
          <div>
            <BoxLink box="all" label="Tìm trong tất cả ticket" />
          </div>
        )}
      </EmptyState>
    )
  }
  if (q.trim()) {
    return (
      <EmptyState icon={SearchX} title="Không tìm thấy ticket">
        <p>Không có ticket nào khớp “{q.trim()}” trong hộp này.</p>
        {box !== 'all' && <BoxLink box="all" label="Tìm trong tất cả ticket" />}
      </EmptyState>
    )
  }
  if (box === 'open') {
    return (
      <EmptyState icon={CircleCheck} title="Đã trả lời hết">
        <p>Không có khách nào đang chờ bạn.</p>
        <BoxLink box="pending" label="Xem ticket đang chờ khách" />
      </EmptyState>
    )
  }
  const titles = {
    pending: 'Không có ticket chờ khách',
    closed: 'Chưa có ticket đã đóng',
    all: 'Chưa có ticket nào',
  }
  return (
    <EmptyState icon={Inbox} title={titles[box]}>
      <p>
        {box === 'all'
          ? 'Tin nhắn đầu tiên của khách sẽ xuất hiện ở đây.'
          : 'Ticket sẽ xuất hiện ở đây khi chuyển sang trạng thái này.'}
      </p>
    </EmptyState>
  )
}
