// Data types, following docs/api.md
export type User = { id: number; email: string; name: string }

export type TicketStatus = 'open' | 'pending' | 'closed'

export type Ticket = {
  id: number
  channel: string
  customerEmail: string
  customerName: string
  subject: string
  status: TicketStatus
  lastMessagePreview: string
  lastMessageAt: string
  createdAt: string
}

export type Delivery = {
  status: 'pending' | 'sent' | 'failed' | 'unsupported'
  error?: 'rejected' | 'unreachable'
}

export type Message = {
  id: string
  ticketId: number
  direction: 'inbound' | 'outbound'
  authorName: string
  body: string
  createdAt: string
  delivery?: Delivery
}

export type DraftSource = { id: string; title: string; heading: string; body: string }

// A reply drafted by the assistant, following docs/ai.md. Not to be confused with the agent's unsent text.
export type AiDraft = {
  id: number
  status: 'pending' | 'ready' | 'handoff' | 'failed'
  body: string | null
  reason: 'no_source' | 'needs_account' | 'complaint' | 'other' | null
  note: string | null
  error: 'quota' | 'unavailable' | null
  sources: DraftSource[]
  createdAt: string
}

export type TicketPage = { tickets: Ticket[]; nextCursor: string | null }

export type TicketCounts = Record<TicketStatus, number>

export type TicketFilter = {
  status?: TicketStatus
  q?: string
  customerEmail?: string
}
