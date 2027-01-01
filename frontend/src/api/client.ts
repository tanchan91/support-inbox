import type { Message, Ticket, TicketCounts, TicketFilter, TicketPage, User } from './types'

export class ApiError extends Error {
  readonly status: number
  readonly code: string
  readonly fields?: Record<string, string>

  constructor(status: number, code: string, message: string, fields?: Record<string, string>) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
    this.fields = fields
  }
}

type ErrorEnvelope = {
  error?: { code?: string; message?: string; fields?: Record<string, string> }
}

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  let response: Response
  try {
    response = await fetch(`/api${path}`, {
      method,
      headers: body === undefined ? undefined : { 'Content-Type': 'application/json' },
      body: body === undefined ? undefined : JSON.stringify(body),
    })
  } catch {
    throw new ApiError(0, 'network_error', 'Không kết nối được tới máy chủ.')
  }

  if (response.status === 204) return undefined as T

  // The proxy (nginx) can return HTML on errors, so do not assume the body is always JSON.
  const data: unknown = await response.json().catch(() => null)

  if (!response.ok) {
    const error = (data as ErrorEnvelope | null)?.error
    throw new ApiError(
      response.status,
      error?.code ?? 'unknown',
      error?.message ?? `Máy chủ trả về lỗi (HTTP ${response.status}).`,
      error?.fields,
    )
  }
  if (data === null) {
    throw new ApiError(response.status, 'invalid_response', 'Phản hồi của máy chủ không hợp lệ.')
  }
  return data as T
}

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
    if (cursor) params.set('cursor', cursor)
    const query = params.toString()
    return request<TicketPage>('GET', query ? `/tickets?${query}` : '/tickets')
  },
  ticketCounts: () => request<{ counts: TicketCounts }>('GET', '/tickets/counts'),
  getTicket: (id: number) => request<{ ticket: Ticket }>('GET', `/tickets/${id}`),
  setTicketStatus: (id: number, status: 'open' | 'closed') =>
    request<{ ticket: Ticket }>('PATCH', `/tickets/${id}`, { status }),
  listMessages: (id: number) => request<{ messages: Message[] }>('GET', `/tickets/${id}/messages`),
  sendMessage: (id: number, clientMessageId: string, body: string) =>
    request<{ message: Message }>('POST', `/tickets/${id}/messages`, { clientMessageId, body }),
}
