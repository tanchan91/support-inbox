import { CircleCheck, MessagesSquare } from 'lucide-react'
import { useNavigate } from 'react-router'
import { EmptyState } from '@/components/EmptyState'
import { Button } from '@/components/ui/button'
import { Kbd } from '@/components/ui/kbd'
import { useInboxParams } from './inboxParams'
import { useTicketCounts, useTicketList } from './queries'

const HEADLINES = {
  open: (count: number) => `${count} ticket cần trả lời`,
  pending: (count: number) => `${count} ticket đang chờ khách`,
  closed: (count: number) => `${count} ticket đã đóng`,
  all: (count: number) => `${count} ticket trong hộp thư`,
}

export function NoSelection() {
  const { box, q, search } = useInboxParams()
  const counts = useTicketCounts().data
  // Same query as the list column, so it makes no extra requests.
  const first = useTicketList(box === 'all' ? undefined : box, q.trim()).data?.pages[0]?.tickets[0]
  const navigate = useNavigate()
  const count = box === 'all' ? counts && counts.open + counts.pending + counts.closed : counts?.[box]

  let title = 'Chọn một ticket để xem hội thoại'
  if (count === 0) title = box === 'open' ? 'Không còn ticket nào cần trả lời' : 'Hộp này đang trống'
  else if (count !== undefined) title = HEADLINES[box](count)

  return (
    <main id="main" tabIndex={-1} className="flex min-w-0 flex-1 items-center justify-center bg-surface max-md:hidden">
      <EmptyState icon={count === 0 ? CircleCheck : MessagesSquare} title={title}>
        {first && count !== 0 && (
          <>
            <Button
              variant="primary"
              className="mt-2 text-sm"
              onClick={() => navigate({ pathname: `/tickets/${first.id}`, search })}
            >
              Mở ticket đầu tiên
            </Button>
            <p className="mt-4 flex justify-center gap-4 whitespace-nowrap">
              <span>
                <Kbd>J</Kbd> <Kbd>K</Kbd> chuyển ticket
              </span>
              <span>
                <Kbd>?</Kbd> phím tắt
              </span>
            </p>
          </>
        )}
      </EmptyState>
    </main>
  )
}
