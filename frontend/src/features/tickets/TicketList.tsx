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
import { TicketFilters } from './TicketFilters'
import { TicketRow } from './TicketRow'
import { TicketSearch } from './TicketSearch'

type Props = {
  className?: string
  // Button to open the sidebar and the quick-search button on a narrow screen.
  leading?: ReactNode
  trailing?: ReactNode
}

export function TicketList({ className, leading, trailing }: Props) {
  const { box, q, topic, urgent, filter, search } = useInboxParams()
  const query = q.trim()
  const list = useTicketList(filter)
  const tickets = list.data?.pages.flatMap((page) => page.tickets)
  const selectedId = Number(useMatch('/tickets/:ticketId')?.params.ticketId)
  const navigate = useNavigate()
  const now = useNow()
  // Below 1024px the sidebar shows no counts (it is collapsed or hidden in the drawer).
  const isDesktop = useIsDesktop()
  const counts = useTicketCounts().data
  const count = box === 'all' ? counts && counts.open + counts.pending + counts.closed : counts?.[box]
  const title = BOXES.find((item) => item.value === box)!.label

  function selectByOffset(offset: 1 | -1) {
    if (!tickets?.length) return
    const index = tickets.findIndex((ticket) => ticket.id === selectedId)
    // If the open ticket is not in the list, start from the first row.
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
        <TicketFilters />
      </div>

      {/* key: changing the box, search text or a filter scrolls back to the top. */}
      <ListScroll key={`${box} ${topic} ${urgent} ${query}`} list={list}>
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

// Scroll area of the list; it loads the next page automatically when near the end.
function ListScroll({ list, children }: { list: ReturnType<typeof useTicketList>; children: ReactNode }) {
  const { hasNextPage, isFetching, isFetchingNextPage, isFetchNextPageError, isPlaceholderData, fetchNextPage } = list
  const scrollRef = useRef<HTMLDivElement>(null)
  const moreRef = useRef<HTMLDivElement>(null)
  const canLoad = hasNextPage && !isPlaceholderData
  // fetchNextPage cancels the reload that is in progress, which leaves the list with old data; wait for that reload to finish first.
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
