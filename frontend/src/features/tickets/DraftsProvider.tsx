import { useCallback, useState, type ReactNode } from 'react'
import { DraftsContext, type Draft } from './drafts'

// Drafts live above the ticket routes, so they are kept when switching tickets,
// and discarded on sign-out (the provider is unmounted).
export function DraftsProvider({ children }: { children: ReactNode }) {
  const [drafts, setDrafts] = useState<Record<number, Draft>>({})

  const saveDraft = useCallback((ticketId: number, draft: Draft) => {
    setDrafts((old) => ({ ...old, [ticketId]: draft }))
  }, [])

  const clearSentDraft = useCallback((ticketId: number, clientMessageId: string) => {
    setDrafts((old) =>
      old[ticketId]?.attempt?.clientMessageId === clientMessageId
        ? { ...old, [ticketId]: { body: '' } }
        : old,
    )
  }, [])

  return <DraftsContext value={{ drafts, saveDraft, clearSentDraft }}>{children}</DraftsContext>
}
