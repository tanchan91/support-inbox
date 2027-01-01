import type { QueryClient, QueryKey } from '@tanstack/react-query'
import { createCoalescer } from './coalesce'
import type { RealtimeEvent } from './connection'

// Every event changes the list and the counts, in every open inbox. On a busy day that made each
// browser reload them several times a second, see docs/load-test.md.
const LIST_GAP_MS = 1000

// Turns real-time events into data reloads, coalescing events that arrive in a burst.
export function createTicketInvalidator(queryClient: QueryClient) {
  let allTickets = false
  let ticketIds = new Set<number>()

  async function reload(predicate: (queryKey: QueryKey) => boolean) {
    const filters = { predicate: ({ queryKey }: { queryKey: QueryKey }) => predicate(queryKey) }
    // invalidateQueries only cancels an in-flight request when the query already has data. On the
    // first load it reuses the old request (which may be stale), so cancel first.
    await queryClient.cancelQueries(filters)
    await queryClient.invalidateQueries(filters)
  }

  const lists = createCoalescer(() => reload(([scope]) => scope === 'tickets' || scope === 'counts'), LIST_GAP_MS)

  // The conversation on screen only reloads for its own events, so it does not need the gap.
  const conversations = createCoalescer(async () => {
    const all = allTickets
    const ids = ticketIds
    allTickets = false
    ticketIds = new Set()
    await reload(
      ([scope, id]) =>
        (scope === 'ticket' || scope === 'messages' || scope === 'ai-draft') && (all || ids.has(id as number)),
    )
  })

  return {
    handle(event: RealtimeEvent) {
      if (event.type === 'ticket.changed') ticketIds.add(event.ticketId)
      else allTickets = true
      lists.request()
      conversations.request()
    },
    dispose() {
      lists.dispose()
      conversations.dispose()
    },
  }
}
