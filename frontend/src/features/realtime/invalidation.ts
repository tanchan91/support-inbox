import type { QueryClient, QueryKey } from '@tanstack/react-query'
import type { RealtimeEvent } from './connection'

const COALESCE_MS = 150

// Turns real-time events into data reloads, coalescing events that arrive in a burst.
export function createTicketInvalidator(queryClient: QueryClient) {
  let allTickets = false
  let ticketIds = new Set<number>()
  let timer: ReturnType<typeof setTimeout> | undefined
  let isRunning = false
  let isDisposed = false

  function schedule() {
    // Only one batch at a time. If each new event cancelled the running batch, a steady burst
    // of events would stop any request from finishing.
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
    // invalidateQueries only cancels an in-flight request when the query already has data. On the
    // first load it reuses the old request (which may be stale), so cancel first.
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
