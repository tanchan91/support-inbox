import { useEffect, useRef, type ReactNode } from 'react'
import { useMatch, useNavigate } from 'react-router'
import { ErrorNotice } from '@/components/ErrorNotice'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { useIsDesktop } from '@/hooks/useMediaQuery'
import { useNow } from '@/hooks/useNow'
import { useShortcuts } from '@/hooks/useShortcuts'
import { cn } from '@/lib/cn'
import { BOXES, useInboxParams } from './inboxParams'
import { ListEmptyState } from './ListEmptyState'
import { useTicketCounts, useTicketList } from './queries'
import { TicketRow } from './TicketRow'
import { TicketSearch } from './TicketSearch'

type Props = {
  className?: string
  // Nút mở thanh bên và nút tìm nhanh trên màn hình hẹp.
  leading?: ReactNode
  trailing?: ReactNode
}

export function TicketList({ className, leading, trailing }: Props) {
  const { box, q, search } = useInboxParams()
  const query = q.trim()
  const list = useTicketList(box === 'all' ? undefined : box, query)
  const tickets = list.data?.pages.flatMap((page) => page.tickets)
  const selectedId = Number(useMatch('/tickets/:ticketId')?.params.ticketId)
  const navigate = useNavigate()
  const now = useNow()
  // Dưới 1024px thanh bên không có số (thu gọn hoặc ẩn trong ngăn kéo).
  const isDesktop = useIsDesktop()
  const counts = useTicketCounts().data
  const count = box === 'all' ? counts && counts.open + counts.pending + counts.closed : counts?.[box]
  const title = BOXES.find((item) => item.value === box)!.label

  function selectByOffset(offset: 1 | -1) {
    if (!tickets?.length) return
    const index = tickets.findIndex((ticket) => ticket.id === selectedId)
    // Ticket đang mở không nằm trong danh sách thì bắt đầu từ dòng đầu.
    const next = index === -1 ? tickets[0] : tickets[index + offset]
    if (next) navigate({ pathname: `/tickets/${next.id}`, search })
  }

  useShortcuts({ j: () => selectByOffset(1), k: () => selectByOffset(-1) })

  return (
    <section aria-label="Danh sách ticket" className={cn('flex min-h-0 flex-col md:border-r', className)}>
      <header className="flex h-14 shrink-0 items-center gap-2 px-4">
        {leading}
        <div className="flex min-w-0 flex-1 items-baseline gap-2">
          <h2 className="truncate text-base font-semibold">{title}</h2>
          {!isDesktop && count !== undefined && (
            <span className="text-xs text-muted-foreground tabular-nums">{count}</span>
          )}
        </div>
        {trailing}
      </header>
      <div className="border-b px-4 pb-3">
        <TicketSearch />
      </div>

      {/* key: đổi hộp hoặc từ khoá thì cuộn lại từ đầu. */}
      <ListScroll key={`${box} ${query}`} list={list}>
        {list.isPending && <ListSkeleton />}
        {list.isError && !list.data && (
          <ErrorNotice className="p-4" error={list.error} onRetry={() => list.refetch()} />
        )}
        {tickets?.length === 0 && !list.isPlaceholderData && <ListEmptyState />}
        <ul>
          {tickets?.map((ticket) => (
            <TicketRow
              key={ticket.id}
              ticket={ticket}
              search={search}
              isSelected={ticket.id === selectedId}
              showStatus={box === 'all' || query !== ''}
              now={now}
            />
          ))}
        </ul>
      </ListScroll>
    </section>
  )
}

// Vùng cuộn của danh sách, tự tải trang tiếp khi gần tới cuối.
function ListScroll({ list, children }: { list: ReturnType<typeof useTicketList>; children: ReactNode }) {
  const { hasNextPage, isFetching, isFetchingNextPage, isFetchNextPageError, isPlaceholderData, fetchNextPage } = list
  const scrollRef = useRef<HTMLDivElement>(null)
  const moreRef = useRef<HTMLDivElement>(null)
  const canLoad = hasNextPage && !isPlaceholderData
  // fetchNextPage huỷ lần tải lại đang chạy, làm danh sách giữ dữ liệu cũ; đợi nó xong đã.
  const autoLoad = canLoad && !isFetching && !isFetchNextPageError

  useEffect(() => {
    if (!autoLoad || !moreRef.current || typeof IntersectionObserver === 'undefined') return
    const observer = new IntersectionObserver(
      ([entry]) => {
        if (entry.isIntersecting) void fetchNextPage()
      },
      { root: scrollRef.current, rootMargin: '200px' },
    )
    observer.observe(moreRef.current)
    return () => observer.disconnect()
  }, [autoLoad, fetchNextPage])

  return (
    <div ref={scrollRef} className="min-h-0 flex-1 overflow-y-auto" aria-busy={list.isPending}>
      {children}
      {isFetchNextPageError && (
        <ErrorNotice className="p-4" error={list.error!} onRetry={() => fetchNextPage()} />
      )}
      {canLoad && (
        <div ref={moreRef} className="flex justify-center p-3">
          <Button variant="ghost" disabled={isFetching} onClick={() => fetchNextPage()}>
            {isFetchingNextPage ? 'Đang tải…' : 'Tải thêm'}
          </Button>
        </div>
      )}
    </div>
  )
}

function ListSkeleton() {
  return (
    <div role="status">
      <span className="sr-only">Đang tải danh sách…</span>
      {[1, 2, 3, 4, 5].map((row) => (
        <div key={row} className="flex gap-3 border-b px-4 py-3">
          <Skeleton className="size-8 rounded-full" />
          <div className="flex-1 space-y-2 py-1">
            <Skeleton className="h-3 w-1/2" />
            <Skeleton className="h-3 w-4/5" />
            <Skeleton className="h-3 w-2/3" />
          </div>
        </div>
      ))}
    </div>
  )
}
