import { createContext, useContext } from 'react'
import type { DraftSource } from '@/api/types'

export type SendAttempt = { clientMessageId: string; body: string; draftId?: number }

export type Draft = {
  body: string
  // The AI draft this text started from. Its sources are copied here so they stay readable
  // even after the server replaces that draft with a newer one.
  aiDraft?: { id: number; sources: DraftSource[] }
  // The last send that did not succeed: sending the same content again reuses the old id.
  attempt?: SendAttempt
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
