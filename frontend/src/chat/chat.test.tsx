import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it } from 'vitest'
import { FakeWebSocket } from '../test/fakeWebSocket'
import { apiError, json, mockApi } from '../test/utils'
import type { Chat, ChatMessage } from './api'
import { ChatApp } from './ChatApp'

type SendBody = { clientMessageId: string; body: string }

const customer = { name: 'Lan', email: 'lan@example.com' }

const agentMessage = (id: string, body: string): ChatMessage => ({
  id,
  from: 'agent',
  authorName: 'Nhân viên Minh',
  body,
  createdAt: new Date().toISOString(),
})

// Fake backend. Accepted messages appear in the list only when the test calls deliver(), like the real queue.
function mockChat({ signedIn = true, closed = false, sendStatus = [] as number[] } = {}) {
  const server = { signedIn, chat: { customer, messages: [] as ChatMessage[], closed } satisfies Chat }
  const sent: SendBody[] = []
  const signedOut = () => apiError(401, 'unauthorized', 'Phiên đã hết hạn')

  const fetchMock = mockApi({
    'GET /api/chat/messages': () => (server.signedIn ? json(server.chat) : signedOut()),
    'POST /api/inbound/chat/session': () => {
      server.signedIn = true
      return json({ customer }, 201)
    },
    'DELETE /api/inbound/chat/session': () => {
      server.signedIn = false
      return new Response(null, { status: 204 })
    },
    'POST /api/inbound/chat/messages': (body) => {
      sent.push(body as SendBody)
      const status = sendStatus.shift() ?? 202
      if (status === 401) {
        server.signedIn = false
        return signedOut()
      }
      if (status !== 202) return apiError(status, 'too_many_requests', 'Bạn gửi hơi nhanh, vui lòng thử lại sau ít giây')
      return json({ status: 'accepted' }, 202)
    },
  })

  function deliver({ clientMessageId, body }: SendBody) {
    server.chat.messages.push({
      id: `server-${clientMessageId}`,
      clientMessageId,
      from: 'customer',
      authorName: customer.name,
      body,
      createdAt: new Date().toISOString(),
    })
  }

  return { server, sent, deliver, fetchMock }
}

function renderChat() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={queryClient}>
      <ChatApp />
    </QueryClientProvider>,
  )
  return userEvent.setup()
}

const composer = () => screen.findByLabelText<HTMLTextAreaElement>('Tin nhắn của bạn')
const log = () => screen.getByRole('log', { name: 'Tin nhắn' })
const receive = (type: string) => act(() => FakeWebSocket.last.receive({ type }))

describe('khung chat của khách', () => {
  it('chưa có phiên thì hỏi tên và email rồi vào hội thoại', async () => {
    const { fetchMock } = mockChat({ signedIn: false })
    const actions = renderChat()

    await actions.type(await screen.findByLabelText('Tên của bạn'), ' Lan ')
    await actions.type(screen.getByLabelText('Email'), 'lan@example.com')
    await actions.click(screen.getByRole('button', { name: 'Bắt đầu trò chuyện' }))

    expect(await composer()).toBe(document.activeElement)
    const session = fetchMock.mock.calls.find(([url]) => url === '/api/inbound/chat/session')!
    expect(JSON.parse(String(session[1]!.body))).toEqual(customer)
  })

  it('Enter gửi, Shift+Enter xuống dòng, đang gõ tiếng Việt thì không gửi', async () => {
    const { sent } = mockChat()
    const actions = renderChat()
    const box = await composer()

    await actions.type(box, 'Một{Shift>}{Enter}{/Shift}hai')
    fireEvent.keyDown(box, { key: 'Enter', isComposing: true })
    fireEvent.keyDown(box, { key: 'Enter', keyCode: 229 })
    expect(sent).toHaveLength(0)

    await actions.keyboard('{Enter}')
    expect(sent.map((item) => item.body)).toEqual(['Một\nhai'])
    expect(box.value).toBe('')
  })

  it('giữ bong bóng đang gửi tới khi máy chủ có tin cùng clientMessageId, không bị trùng', async () => {
    const { sent, deliver } = mockChat()
    const actions = renderChat()

    await actions.type(await composer(), 'Xin chào{Enter}')
    const bubble = within(log()).getByText('Xin chào')
    expect(within(log()).getByText('Đang gửi…')).toBeTruthy()

    deliver(sent[0])
    receive('changed')

    await waitFor(() => expect(within(log()).queryByText('Đang gửi…')).toBeNull())
    // The same element: React did not remove and re-add the bubble.
    expect(within(log()).getByText('Xin chào')).toBe(bubble)
  })

  it('429 thì giữ tin, báo lỗi và gửi lại đúng clientMessageId', async () => {
    const { sent } = mockChat({ sendStatus: [429] })
    const actions = renderChat()

    await actions.type(await composer(), 'Xin chào{Enter}')
    expect(await within(log()).findByText(/Bạn gửi hơi nhanh/)).toBeTruthy()
    expect(within(log()).getByText('Xin chào')).toBeTruthy()

    await actions.click(screen.getByRole('button', { name: 'Gửi lại' }))
    await waitFor(() => expect(sent).toHaveLength(2))
    expect(sent[1].clientMessageId).toBe(sent[0].clientMessageId)
    expect(screen.queryByRole('button', { name: 'Gửi lại' })).toBeNull()
  })

  it('hết phiên giữa chừng thì về biểu mẫu và không mất tin đang viết', async () => {
    mockChat({ sendStatus: [401] })
    const actions = renderChat()

    await actions.type(await composer(), 'Đơn của tôi đâu{Enter}')
    expect(await screen.findByText(/Tin bạn đang viết vẫn được giữ lại/)).toBeTruthy()

    // The name and email are already filled in from the expired session.
    await actions.click(screen.getByRole('button', { name: 'Bắt đầu trò chuyện' }))
    expect((await composer()).value).toBe('Đơn của tôi đâu')
  })

  it('cuộc trò chuyện đã đóng thì báo nhắn tiếp sẽ mở cuộc mới', async () => {
    mockChat({ closed: true })
    renderChat()

    expect(await screen.findByText(/Cuộc trò chuyện đã được đóng/)).toBeTruthy()
    expect(await composer()).toBeTruthy()
  })

  it('sự kiện WebSocket thì tải lại và hiện tên nhân viên', async () => {
    const { server } = mockChat()
    renderChat()
    await composer()
    expect(FakeWebSocket.last.url).toContain('/api/chat/ws')

    server.chat.messages.push(agentMessage('a1', 'Chào chị Lan'))
    receive('changed')

    expect(await screen.findByText('Chào chị Lan')).toBeTruthy()
    expect(within(log()).getByText('Nhân viên Minh')).toBeTruthy()
  })

  it('kết thúc trò chuyện thì xác nhận rồi xoá phiên và lịch sử', async () => {
    const { server } = mockChat()
    server.chat.messages.push(agentMessage('a1', 'Chào chị Lan'))
    const actions = renderChat()

    await actions.click(await screen.findByRole('button', { name: 'Tuỳ chọn' }))
    await actions.click(await screen.findByRole('menuitem', { name: 'Kết thúc trò chuyện' }))
    expect(screen.getByRole('dialog').textContent).toContain('không xem lại được')
    await actions.keyboard('{Escape}')
    await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Tuỳ chọn' })))

    await actions.click(screen.getByRole('button', { name: 'Tuỳ chọn' }))
    await actions.click(await screen.findByRole('menuitem', { name: 'Kết thúc trò chuyện' }))
    await actions.click(screen.getByRole('button', { name: 'Kết thúc' }))

    expect(await screen.findByLabelText<HTMLInputElement>('Tên của bạn')).toHaveProperty('value', '')
    expect(screen.queryByText('Chào chị Lan')).toBeNull()
  })
})
