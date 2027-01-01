import { useCallback, useState, type ReactNode } from 'react'
import { DraftsContext, type Draft } from './drafts'

// Bản nháp nằm trên các route ticket nên không mất khi chuyển ticket,
// và bị huỷ khi đăng xuất (provider bị unmount).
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
