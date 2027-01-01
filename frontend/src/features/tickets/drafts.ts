import { createContext, useContext } from 'react'

export type Draft = {
  body: string
  // Lần gửi gần nhất chưa thành công: gửi lại đúng nội dung này thì dùng lại id cũ.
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
