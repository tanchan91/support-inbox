import { createContext, useContext } from 'react'

export type Draft = {
  body: string
  // The last send that did not succeed: sending the same content again reuses the old id.
  attempt?: { clientMessageId: string; body: string }
}

export type Drafts = {
  drafts: Record<number, Draft>
  saveDraft: (ticketId: number, draft: Draft) => void
  clearSentDraft: (ticketId: number, clientMessageId: string) => void
}

export const DraftsContext = createContext<Drafts | null>(null)

export function useDrafts(): Drafts {
  const value = useContext(DraftsContext)
  if (!value) throw new Error('useDrafts phải nằm trong DraftsProvider')
  return value
}
