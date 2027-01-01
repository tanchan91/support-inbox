import { screen, waitFor, within } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import type { Message } from '../../api/types'
import { apiError, json, makeMessage, makeTicket, mockApi, renderApp, user } from '../../test/utils'

type SendBody = { clientMessageId: string; body: string }

// Backend giả cho một ticket; failures là số lần gửi đầu tiên bị lỗi.
function mockConversation({ failures = 0 } = {}) {
  const messages: Message[] = [makeMessage()]
  const sent: SendBody[] = []
  const second = makeTicket({ id: 2, customerName: 'Khách B', subject: 'Hỏi hoá đơn' })

  mockApi({
    'GET /api/auth/me': () => json({ user }),
    'GET /api/tickets': () => json({ tickets: [makeTicket(), second], nextCursor: null }),
    'GET /api/tickets/1': () => json({ ticket: makeTicket() }),
    'GET /api/tickets/1/messages': () => json({ messages }),
    'GET /api/tickets/2': () => json({ ticket: second }),
    'GET /api/tickets/2/messages': () => json({ messages: [] }),
    'POST /api/tickets/1/messages': (body) => {
      const payload = body as SendBody
      sent.push(payload)
      if (sent.length <= failures) return apiError(500, 'internal', 'Lỗi máy chủ')
      const message = makeMessage({ id: 'm2', direction: 'outbound', body: payload.body })
      messages.push(message)
      return json({ message }, 201)
    },
  })
  return sent
}

const replyBox = () => screen.findByLabelText<HTMLTextAreaElement>('Nội dung trả lời')
const sendButton = () => screen.getByRole('button', { name: 'Gửi' })

describe('danh sách ticket', () => {
  it('đổi bộ lọc thì đổi query và tải thêm bằng cursor', async () => {
    const queries: string[] = []
    mockApi({
      'GET /api/auth/me': () => json({ user }),
      'GET /api/tickets': (_body, url) => {
        queries.push(url.search)
        if (url.searchParams.get('status') !== 'closed') {
          return json({ tickets: [makeTicket()], nextCursor: null })
        }
        return url.searchParams.has('cursor')
          ? json({ tickets: [makeTicket({ id: 3, customerName: 'Khách C' })], nextCursor: null })
          : json({
              tickets: [makeTicket({ id: 2, customerName: 'Khách B', status: 'closed' })],
              nextCursor: 'trang-2',
            })
      },
    })
    const actions = renderApp('/')
    expect(await screen.findByRole('link', { name: /Khách A/ })).toBeTruthy()

    await actions.click(screen.getByRole('button', { name: 'Đã đóng' }))
    expect(await screen.findByRole('link', { name: /Khách B/ })).toBeTruthy()
    expect(queries).toContain('?status=closed')

    await actions.click(screen.getByRole('button', { name: 'Tải thêm' }))
    expect(await screen.findByRole('link', { name: /Khách C/ })).toBeTruthy()
    expect(queries).toContain('?status=closed&cursor=trang-2')
  })

  it('hiện trạng thái rỗng', async () => {
    mockApi({
      'GET /api/auth/me': () => json({ user }),
      'GET /api/tickets': () => json({ tickets: [], nextCursor: null }),
    })

    renderApp('/')

    expect(await screen.findByText('Không có ticket nào.')).toBeTruthy()
  })
})

describe('hội thoại', () => {
  it('mở ticket, trả lời và thấy tin mới', async () => {
    const sent = mockConversation()
    const actions = renderApp('/')
    await actions.click(await screen.findByRole('link', { name: /Khách A/ }))

    await actions.type(await replyBox(), 'Chào bạn')
    await actions.click(sendButton())

    const main = screen.getByRole('main')
    await waitFor(() => expect(within(main).getByText('Chào bạn', { selector: '.body' })).toBeTruthy())
    await waitFor(async () => expect((await replyBox()).value).toBe(''))
    expect(sent).toHaveLength(1)
    expect(sent[0].clientMessageId).toMatch(/^[0-9a-f-]{36}$/)
  })

  it('gửi lỗi thì giữ bản nháp và gửi lại đúng clientMessageId', async () => {
    const sent = mockConversation({ failures: 1 })
    const actions = renderApp('/tickets/1')

    await actions.type(await replyBox(), 'Chào bạn')
    await actions.click(sendButton())
    expect((await screen.findByRole('alert')).textContent).toContain('Lỗi máy chủ')
    expect((await replyBox()).value).toBe('Chào bạn')

    // Chuyển sang ticket khác rồi quay lại: nháp không bị lẫn và không bị mất.
    await actions.click(screen.getByRole('link', { name: /Khách B/ }))
    await screen.findByRole('heading', { name: 'Hỏi hoá đơn' })
    expect((await replyBox()).value).toBe('')
    await actions.click(screen.getByRole('link', { name: /Khách A/ }))
    expect((await replyBox()).value).toBe('Chào bạn')

    await actions.click(sendButton())
    await waitFor(() => expect(sent).toHaveLength(2))
    expect(sent[1].clientMessageId).toBe(sent[0].clientMessageId)
  })

  it('sửa nội dung sau khi lỗi, hoặc gửi tin mới, thì dùng id mới', async () => {
    const sent = mockConversation({ failures: 1 })
    const actions = renderApp('/tickets/1')

    await actions.type(await replyBox(), 'Một')
    await actions.click(sendButton())
    await screen.findByRole('alert')
    await actions.type(await replyBox(), ' hai')
    await actions.click(sendButton())
    await waitFor(async () => expect((await replyBox()).value).toBe(''))

    await actions.type(await replyBox(), 'Một hai')
    await actions.click(sendButton())
    await waitFor(() => expect(sent).toHaveLength(3))
    expect(new Set(sent.map((item) => item.clientMessageId)).size).toBe(3)
  })

  it('ticket đã đóng thì không có ô trả lời', async () => {
    const ticket = makeTicket({ status: 'closed' })
    mockApi({
      'GET /api/auth/me': () => json({ user }),
      'GET /api/tickets': () => json({ tickets: [ticket], nextCursor: null }),
      'GET /api/tickets/1': () => json({ ticket }),
      'GET /api/tickets/1/messages': () => json({ messages: [makeMessage()] }),
    })

    renderApp('/tickets/1')

    expect(await screen.findByText(/Ticket đã đóng nên không thể trả lời/)).toBeTruthy()
    expect(screen.queryByLabelText('Nội dung trả lời')).toBeNull()
    expect(screen.getByRole('button', { name: 'Mở lại' })).toBeTruthy()
  })
})
