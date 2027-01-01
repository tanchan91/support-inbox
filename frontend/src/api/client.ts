import { request } from './request'
import type {
  AiDraft,
  FirstResponseReport,
  LabelChange,
  Message,
  Ticket,
  TicketCounts,
  TicketFilter,
  TicketPage,
  User,
} from './types'

export { ApiError } from './request'

export const api = {
  login: (email: string, password: string) =>
    request<{ user: User }>('POST', '/auth/login', { email, password }),
  logout: () => request<void>('POST', '/auth/logout'),
  me: () => request<{ user: User }>('GET', '/auth/me'),

  listTickets: (filter: TicketFilter, cursor: string | null) => {
    const params = new URLSearchParams()
    if (filter.status) params.set('status', filter.status)
    if (filter.q) params.set('q', filter.q)
    if (filter.customerEmail) params.set('customerEmail', filter.customerEmail)
    if (filter.topic) params.set('topic', filter.topic)
    if (filter.urgent !== undefined) params.set('urgent', String(filter.urgent))
    if (cursor) params.set('cursor', cursor)
    const query = params.toString()
    return request<TicketPage>('GET', query ? `/tickets?${query}` : '/tickets')
  },
  ticketCounts: () => request<{ counts: TicketCounts }>('GET', '/tickets/counts'),
  getTicket: (id: number) => request<{ ticket: Ticket }>('GET', `/tickets/${id}`),
  setTicketStatus: (id: number, status: 'open' | 'closed') =>
    request<{ ticket: Ticket }>('PATCH', `/tickets/${id}`, { status }),
  setLabels: (id: number, change: LabelChange) =>
    request<{ ticket: Ticket }>('PATCH', `/tickets/${id}/labels`, change),
  listMessages: (id: number) => request<{ messages: Message[] }>('GET', `/tickets/${id}/messages`),
  sendMessage: (id: number, clientMessageId: string, body: string, draftId?: number) =>
    request<{ message: Message }>('POST', `/tickets/${id}/messages`, { clientMessageId, body, draftId }),
  getAiDraft: (id: number) => request<{ draft: AiDraft | null }>('GET', `/tickets/${id}/draft`),
  requestAiDraft: (id: number) => request<{ draft: AiDraft | null }>('POST', `/tickets/${id}/draft`),
  dismissAiDraft: (id: number, draftId: number) => request<void>('DELETE', `/tickets/${id}/draft?draftId=${draftId}`),
  firstResponse: (days: number, channel: string | null) => {
    const params = new URLSearchParams({ days: String(days) })
    if (channel) params.set('channel', channel)
    return request<{ report: FirstResponseReport }>('GET', `/reports/first-response?${params}`)
  },
  retryMessage: (ticketId: number, messageId: string) =>
    request<{ message: Message }>('POST', `/tickets/${ticketId}/messages/${messageId}/retry`),
}
