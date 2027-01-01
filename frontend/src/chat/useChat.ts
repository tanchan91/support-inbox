import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { ApiError } from '@/api/request'
import { chatApi } from './api'
import { CHAT_KEY } from './realtime'

export const isSignedOut = (error: Error | null) => error instanceof ApiError && error.status === 401

export function useChat(pollInterval: number | false) {
  return useQuery({ queryKey: CHAT_KEY, queryFn: chatApi.load, refetchInterval: pollInterval })
}

// A message the server list does not contain yet. No error means it is still on its way.
export type PendingMessage = { clientMessageId: string; body: string; createdAt: string; error?: string }

// The customer's unsent text. It lives above the screens so it survives an expired session.
export function useOutbox(serverIds: Set<string>) {
  const queryClient = useQueryClient()
  const [draft, setDraft] = useState('')
  const [pending, setPending] = useState<PendingMessage[]>([])

  // Once the server list contains a message, drop our copy. Adjusting during render (not in an
  // effect) means the two are never on screen together.
  if (pending.some((item) => serverIds.has(item.clientMessageId))) {
    setPending(pending.filter((item) => !serverIds.has(item.clientMessageId)))
  }

  function setError(clientMessageId: string, error: string | undefined) {
    setPending((list) => list.map((item) => (item.clientMessageId === clientMessageId ? { ...item, error } : item)))
  }

  // Also used to resend: the same clientMessageId lets the server ignore a duplicate.
  async function deliver(clientMessageId: string, body: string) {
    setError(clientMessageId, undefined)
    try {
      await chatApi.send(clientMessageId, body)
    } catch (error) {
      if (!isSignedOut(error as Error)) {
        setError(clientMessageId, (error as Error).message)
        return
      }
      // The session expired: put the text back in the compose box; the reload below shows the intro form.
      setPending((list) => list.filter((item) => item.clientMessageId !== clientMessageId))
      setDraft((current) => (current ? `${body}\n${current}` : body))
    }
    // 202 only means accepted, so reload now instead of waiting for the next event.
    await queryClient.invalidateQueries({ queryKey: CHAT_KEY })
  }

  function send() {
    const body = draft.trim()
    if (!body) return
    const clientMessageId = crypto.randomUUID()
    setPending((list) => [...list, { clientMessageId, body, createdAt: new Date().toISOString() }])
    setDraft('')
    deliver(clientMessageId, body)
  }

  // A new session cannot see what the old one accepted, so only unsent messages are still meaningful.
  function keepFailedOnly() {
    setPending((list) => list.filter((item) => item.error))
  }

  function clear() {
    setPending([])
    setDraft('')
  }

  return { draft, setDraft, pending, send, resend: deliver, keepFailedOnly, clear }
}

export type Outbox = ReturnType<typeof useOutbox>
