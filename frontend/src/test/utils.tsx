import { QueryClientProvider } from '@tanstack/react-query'
import { render } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, useLocation } from 'react-router'
import { vi } from 'vitest'
import { createQueryClient } from '../api/queryClient'
import type { Message, Ticket, User } from '../api/types'
import { App } from '../App'

export const user: User = { id: 1, email: 'nhanvien@example.com', name: 'Nhân viên A' }

export function makeTicket(overrides: Partial<Ticket> = {}): Ticket {
  return {
    id: 1,
    channel: 'web',
    customerEmail: 'khach@example.com',
    customerName: 'Khách A',
    subject: 'Không đăng nhập được',
    status: 'open',
    lastMessagePreview: 'Tôi quên mật khẩu',
    lastMessageAt: '2027-01-01T08:00:00Z',
    createdAt: '2027-01-01T08:00:00Z',
    topic: null,
    topicBy: null,
    urgent: false,
    urgentBy: null,
    ...overrides,
  }
}

export function makeMessage(overrides: Partial<Message> = {}): Message {
  return {
    id: 'm1',
    ticketId: 1,
    direction: 'inbound',
    authorName: 'Khách A',
    body: 'Tôi quên mật khẩu',
    createdAt: '2027-01-01T08:00:00Z',
    ...overrides,
  }
}

export function json(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), { status })
}

export function apiError(status: number, code: string, message: string): Response {
  return json({ error: { code, message } }, status)
}

type Handler = (body: unknown, url: URL) => Response

const defaults: Record<string, Handler> = {
  'GET /api/tickets/counts': () => json({ counts: { open: 3, pending: 1, closed: 12 } }),
}

// Keys look like "GET /api/tickets"; the query string is read from the url inside the handler.
export function mockApi(routes: Record<string, Handler>) {
  const fetchMock = vi.fn(async (input: string, init?: RequestInit) => {
    const url = new URL(input, 'http://localhost')
    const key = `${init?.method ?? 'GET'} ${url.pathname}`
    const handler = routes[key] ?? defaults[key]
    if (!handler) return apiError(404, 'not_found', `Chưa mock ${key}`)
    return handler(init?.body ? JSON.parse(String(init.body)) : undefined, url)
  })
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

// Lets tests read the current URL.
function LocationProbe() {
  const { pathname, search } = useLocation()
  return <output data-testid="location">{pathname + search}</output>
}

export function renderApp(path = '/') {
  const queryClient = createQueryClient({ queries: { retry: false } })
  render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={[path]}>
        <App />
        <LocationProbe />
      </MemoryRouter>
    </QueryClientProvider>,
  )
  return userEvent.setup()
}
