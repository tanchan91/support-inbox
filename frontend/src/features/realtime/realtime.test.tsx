import { QueryClientProvider } from '@tanstack/react-query'
import { act, render, screen, waitFor, within } from '@testing-library/react'
import { StrictMode } from 'react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router'
import { describe, expect, it, vi } from 'vitest'
import { createQueryClient } from '../../api/queryClient'
import type { Message } from '../../api/types'
import { App } from '../../App'
import { FakeWebSocket } from '../../test/fakeWebSocket'
import { apiError, json, makeMessage, makeTicket, mockApi, renderApp, user } from '../../test/utils'

const routes = {
  'GET /api/auth/me': () => json({ user }),
  'GET /api/tickets': () => json({ tickets: [], nextCursor: null }),
  'POST /api/auth/logout': () => new Response(null, { status: 204 }),
}
const openSockets = () => FakeWebSocket.instances.filter((socket) => !socket.isClosed)
const accountButton = () => screen.findByRole('button', { name: `Tài khoản ${user.name}` })

describe('real time trong ứng dụng', () => {
  it('mở một socket sau khi đăng nhập và đóng khi đăng xuất, kể cả StrictMode', async () => {
    mockApi(routes)
    render(
      <StrictMode>
        <QueryClientProvider client={createQueryClient({ queries: { retry: false } })}>
          <MemoryRouter>
            <App />
          </MemoryRouter>
        </QueryClientProvider>
      </StrictMode>,
    )
    const button = await accountButton()
    expect(openSockets()).toHaveLength(1)
    expect(FakeWebSocket.last.url).toBe(`ws://${window.location.host}/api/ws`)

    const actions = userEvent.setup()
    await actions.click(button)
    await actions.click(await screen.findByRole('menuitem', { name: 'Đăng xuất' }))

    await screen.findByLabelText('Mật khẩu')
    expect(openSockets()).toHaveLength(0)
  })

  it('chưa đăng nhập thì không mở socket', async () => {
    mockApi({ 'GET /api/auth/me': () => apiError(401, 'unauthorized', 'Chưa đăng nhập') })
    renderApp('/')
    await screen.findByLabelText('Mật khẩu')
    expect(FakeWebSocket.instances).toHaveLength(0)
  })

  it('ticket.changed thì hiện tin mới ngay, không đợi polling', async () => {
    const messages: Message[] = [makeMessage()]
    mockApi({
      ...routes,
      'GET /api/tickets/1': () => json({ ticket: makeTicket() }),
      'GET /api/tickets/1/messages': () => json({ messages }),
    })
    renderApp('/tickets/1')
    const log = await screen.findByRole('log')

    messages.push(makeMessage({ id: 'm2', body: 'Vẫn chưa vào được' }))
    act(() => FakeWebSocket.last.receive({ type: 'ticket.changed', ticketId: 1 }))

    await waitFor(() => expect(within(log).getByText('Vẫn chưa vào được')).toBeTruthy())
  })

  it('polling 5 giây khi mất nối, 60 giây khi đang nối', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    try {
      const fetchMock = mockApi(routes)
      renderApp('/')
      await accountButton()
      const countCalls = () => fetchMock.mock.calls.filter(([url]) => url === '/api/tickets/counts').length
      // Number of reloads within the given time span.
      async function callsDuring(ms: number) {
        const before = countCalls()
        await act(() => vi.advanceTimersByTimeAsync(ms))
        return countCalls() - before
      }

      expect(await callsDuring(11_000)).toBe(2)

      act(() => FakeWebSocket.last.receive({ type: 'ready' }))
      // The reload batch triggered by ready.
      await act(() => vi.advanceTimersByTimeAsync(500))
      expect(await callsDuring(50_000)).toBe(0)
      expect(await callsDuring(11_000)).toBe(1)

      act(() => FakeWebSocket.last.drop())
      expect(await callsDuring(11_000)).toBeGreaterThanOrEqual(2)
    } finally {
      vi.useRealTimers()
    }
  })
})
