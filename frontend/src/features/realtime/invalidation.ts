import type { QueryClient, QueryKey } from '@tanstack/react-query'
import { createCoalescer } from './coalesce'
import type { RealtimeEvent } from './connection'

// Turns real-time events into data reloads, coalescing events that arrive in a burst.
export function createTicketInvalidator(queryClient: QueryClient) {
  let allTickets = false
  let ticketIds = new Set<number>()

  const coalescer = createCoalescer(async () => {
    const all = allTickets
    const ids = ticketIds
    allTickets = false
    ticketIds = new Set()

    const filters = {
      predicate: ({ queryKey: [scope, id] }: { queryKey: QueryKey }) =>
        scope === 'tickets' ||
        scope === 'counts' ||
        ((scope === 'ticket' || scope === 'messages' || scope === 'ai-draft') && (all || ids.has(id as number))),
    }
    // invalidateQueries only cancels an in-flight request when the query already has data. On the
    // first load it reuses the old request (which may be stale), so cancel first.
    await queryClient.cancelQueries(filters)
    await queryClient.invalidateQueries(filters)
  })

  return {
    handle(event: RealtimeEvent) {
      if (event.type === 'ticket.changed') ticketIds.add(event.ticketId)
      else allTickets = true
      coalescer.request()
    },
    dispose: coalescer.dispose,
  }
}
