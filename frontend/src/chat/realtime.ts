import type { QueryClient } from '@tanstack/react-query'
import { createCoalescer } from '@/features/realtime/coalesce'

export const CHAT_KEY = ['chat'] as const

// Every chat event (ready, resync, changed) means the same thing: reload the conversation.
export function createChatInvalidator(queryClient: QueryClient) {
  const coalescer = createCoalescer(async () => {
    // Cancel first: a request that started before the event may return stale data.
    await queryClient.cancelQueries({ queryKey: CHAT_KEY })
    await queryClient.invalidateQueries({ queryKey: CHAT_KEY })
  })
  return { handle: coalescer.request, dispose: coalescer.dispose }
}
