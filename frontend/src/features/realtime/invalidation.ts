import type { QueryClient, QueryKey } from '@tanstack/react-query'
import type { RealtimeEvent } from './connection'

const COALESCE_MS = 150

// Đổi sự kiện real time thành việc tải lại dữ liệu, gộp các sự kiện đến dồn dập.
export function createTicketInvalidator(queryClient: QueryClient) {
  let allTickets = false
  let ticketIds = new Set<number>()
  let timer: ReturnType<typeof setTimeout> | undefined
  let isRunning = false
  let isDisposed = false

  function schedule() {
    // Mỗi lúc chỉ một đợt. Nếu huỷ đợt đang chạy liên tục thì sự kiện dồn dập
    // sẽ làm không request nào kịp xong.
    if (isDisposed || isRunning || timer !== undefined) return
    timer = setTimeout(flush, COALESCE_MS)
  }

  async function flush() {
    timer = undefined
    isRunning = true
    const all = allTickets
    const ids = ticketIds
    allTickets = false
    ticketIds = new Set()

    const filters = {
      predicate: ({ queryKey: [scope, id] }: { queryKey: QueryKey }) =>
        scope === 'tickets' ||
        scope === 'counts' ||
        ((scope === 'ticket' || scope === 'messages') && (all || ids.has(id as number))),
    }
    // invalidateQueries chỉ huỷ request đang chạy khi query đã có dữ liệu. Lần tải đầu
    // thì nó dùng lại request cũ (có thể đã lỗi thời), nên phải huỷ trước.
    await queryClient.cancelQueries(filters)
    await queryClient.invalidateQueries(filters)

    isRunning = false
    if (allTickets || ticketIds.size > 0) schedule()
  }

  return {
    handle(event: RealtimeEvent) {
      if (event.type === 'ticket.changed') ticketIds.add(event.ticketId)
      else allTickets = true
      schedule()
    },
    dispose() {
      isDisposed = true
      clearTimeout(timer)
    },
  }
}
