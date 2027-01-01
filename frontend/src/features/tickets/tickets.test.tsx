import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import type { Message } from '../../api/types'
import { apiError, json, makeMessage, makeTicket, mockApi, renderApp, user } from '../../test/utils'

type SendBody = { clientMessageId: string; body: string }

// Fake backend for one ticket; failures is the number of first sends that fail.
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
const sendButton = () => screen.getByRole('button', { name: 'Gửi trả lời' })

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

    await actions.click(screen.getByRole('link', { name: /Đã đóng/ }))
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

    expect(await screen.findByText('Đã trả lời hết')).toBeTruthy()
  })
})

describe('hội thoại', () => {
  it('mở ticket, trả lời và thấy tin mới', async () => {
    const sent = mockConversation()
    const actions = renderApp('/')
    await actions.click(await screen.findByRole('link', { name: /Khách A/ }))

    await actions.type(await replyBox(), 'Chào bạn')
    await actions.click(sendButton())

    const log = screen.getByRole('log', { name: 'Tin nhắn' })
    await waitFor(() => expect(within(log).getByText('Chào bạn')).toBeTruthy())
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

    // Switch to another ticket and back: the draft is neither mixed up nor lost.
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

const location = () => screen.getByTestId('location').textContent

describe('URL, tìm kiếm và phím tắt', () => {
  it('hộp và từ khoá nằm trên URL và trong request; mở ticket vẫn giữ', async () => {
    const queries: string[] = []
    mockApi({
      'GET /api/auth/me': () => json({ user }),
      'GET /api/tickets': (_body, url) => {
        queries.push(url.search)
        return json({ tickets: [makeTicket({ status: 'closed' })], nextCursor: null })
      },
      'GET /api/tickets/1': () => json({ ticket: makeTicket({ status: 'closed' }) }),
      'GET /api/tickets/1/messages': () => json({ messages: [] }),
    })
    const actions = renderApp('/?box=closed')

    await actions.type(await screen.findByRole('searchbox', { name: 'Tìm trong hộp này' }), 'an')
    await waitFor(() => expect(queries).toContain('?status=closed&q=an'))
    expect(queries).not.toContain('?status=closed&q=a')
    expect(location()).toBe('/?box=closed&q=an')

    await actions.click(screen.getByRole('link', { name: /Khách A/ }))
    expect(location()).toBe('/tickets/1?box=closed&q=an')
  })

  it('J mở ticket sau, phím tắt không chạy khi đang gõ', async () => {
    mockConversation()
    const actions = renderApp('/')
    await screen.findByRole('link', { name: /Khách A/ })

    await actions.keyboard('j')
    expect(location()).toBe('/tickets/1')

    await actions.type(await replyBox(), 'jk?/r')
    expect(location()).toBe('/tickets/1')
    expect((await replyBox()).value).toBe('jk?/r')
    expect(screen.queryByRole('dialog')).toBeNull()

    await actions.tab()
    ;(document.activeElement as HTMLElement).blur()
    await actions.keyboard('j')
    expect(location()).toBe('/tickets/2')

    await actions.keyboard('?')
    expect(await screen.findByRole('dialog', { name: 'Phím tắt' })).toBeTruthy()
    await actions.keyboard('k')
    expect(location()).toBe('/tickets/2')
  })

  it('ticket đang mở không còn trong danh sách thì hội thoại vẫn hiện', async () => {
    mockApi({
      'GET /api/auth/me': () => json({ user }),
      'GET /api/tickets': () => json({ tickets: [], nextCursor: null }),
      'GET /api/tickets/1': () => json({ ticket: makeTicket({ status: 'pending' }) }),
      'GET /api/tickets/1/messages': () => json({ messages: [makeMessage()] }),
    })

    renderApp('/tickets/1')

    expect(await screen.findByRole('heading', { name: 'Không đăng nhập được' })).toBeTruthy()
    expect(await screen.findByRole('log')).toBeTruthy()
  })
})

describe('gửi và đóng ticket', () => {
  it('Ctrl+Enter gửi đúng một lần, kể cả bấm liên tiếp', async () => {
    const sent = mockConversation()
    const actions = renderApp('/tickets/1')
    const box = await replyBox()
    await actions.type(box, 'Chào bạn')

    // While composing text with an input method, do not send.
    fireEvent.keyDown(box, { key: 'Enter', ctrlKey: true, isComposing: true })
    expect(sent).toHaveLength(0)

    act(() => {
      fireEvent.keyDown(box, { key: 'Enter', ctrlKey: true })
      fireEvent.keyDown(box, { key: 'Enter', ctrlKey: true })
    })
    await waitFor(async () => expect((await replyBox()).value).toBe(''))
    expect(sent).toHaveLength(1)
  })

  it('đóng ticket thì có toast "Mở lại" để mở lại', async () => {
    let ticket = makeTicket()
    const changes: unknown[] = []
    mockApi({
      'GET /api/auth/me': () => json({ user }),
      'GET /api/tickets': () => json({ tickets: [ticket], nextCursor: null }),
      'GET /api/tickets/1': () => json({ ticket }),
      'GET /api/tickets/1/messages': () => json({ messages: [makeMessage()] }),
      'PATCH /api/tickets/1': (body) => {
        changes.push(body)
        ticket = { ...ticket, status: (body as { status: 'open' | 'closed' }).status }
        return json({ ticket })
      },
    })
    const actions = renderApp('/tickets/1')

    await actions.click(await screen.findByRole('button', { name: 'Đóng ticket' }))
    const toasts = screen.getByRole('region', { name: /Thông báo/ })
    await actions.click(await within(toasts).findByRole('button', { name: 'Mở lại' }))

    expect(await screen.findByRole('button', { name: 'Đóng ticket' })).toBeTruthy()
    expect(changes).toEqual([{ status: 'closed' }, { status: 'open' }])
  })
})

describe('nội dung và thông tin khách', () => {
  it('chỉ biến link http/https thành link, không render HTML', async () => {
    mockApi({
      'GET /api/auth/me': () => json({ user }),
      'GET /api/tickets': () => json({ tickets: [], nextCursor: null }),
      'GET /api/tickets/1': () => json({ ticket: makeTicket() }),
      'GET /api/tickets/1/messages': () =>
        json({ messages: [makeMessage({ body: 'Lỗi ở https://example.com/x. javascript:alert(1) <img src=x>' })] }),
    })

    renderApp('/tickets/1')

    const log = await screen.findByRole('log')
    const link = within(log).getByRole('link')
    expect(link.getAttribute('href')).toBe('https://example.com/x')
    expect(link.getAttribute('rel')).toBe('noopener noreferrer')
    expect(log.textContent).toContain('javascript:alert(1) <img src=x>')
    expect(log.querySelector('img')).toBeNull()
  })

  it('liệt kê ticket khác của khách, không gồm ticket đang mở', async () => {
    const other = makeTicket({ id: 7, subject: 'Đổi mật khẩu', status: 'closed' })
    const emails: (string | null)[] = []
    mockApi({
      'GET /api/auth/me': () => json({ user }),
      'GET /api/tickets': (_body, url) => {
        const email = url.searchParams.get('customerEmail')
        if (email) emails.push(email)
        return json({ tickets: email ? [makeTicket(), other] : [], nextCursor: null })
      },
      'GET /api/tickets/1': () => json({ ticket: makeTicket() }),
      'GET /api/tickets/1/messages': () => json({ messages: [] }),
    })

    renderApp('/tickets/1')

    const panel = await screen.findByRole('complementary', { name: 'Thông tin khách' })
    const section = await within(panel).findByRole('region', { name: 'Ticket khác của khách' })
    expect(await within(section).findByRole('link', { name: /Đổi mật khẩu/ })).toBeTruthy()
    expect(within(section).getAllByRole('link')).toHaveLength(1)
    expect(emails).toContain('khach@example.com')
  })
})

describe('sao chép email và ticket không tồn tại', () => {
  const routes = {
    'GET /api/auth/me': () => json({ user }),
    'GET /api/tickets': () => json({ tickets: [], nextCursor: null }),
    'GET /api/tickets/1': () => json({ ticket: makeTicket() }),
    'GET /api/tickets/1/messages': () => json({ messages: [] }),
  }

  it('sao chép email và báo "Đã sao chép"', async () => {
    mockApi(routes)
    const actions = renderApp('/tickets/1')
    // userEvent.setup() already installs a fake clipboard.
    await actions.click(await screen.findByRole('button', { name: 'Sao chép email' }))

    expect(await screen.findByText('Đã sao chép')).toBeTruthy()
    expect(await navigator.clipboard.readText()).toBe('khach@example.com')
  })

  it('không sao chép được thì báo lỗi', async () => {
    mockApi(routes)
    const actions = renderApp('/tickets/1')
    const button = await screen.findByRole('button', { name: 'Sao chép email' })
    vi.spyOn(navigator.clipboard, 'writeText').mockRejectedValue(new Error('denied'))

    await actions.click(button)

    expect(await screen.findByText(/Không sao chép được email/)).toBeTruthy()
    expect(screen.queryByText('Đã sao chép')).toBeNull()
  })

  it('ticket không tồn tại thì không có nút thử lại', async () => {
    mockApi({ ...routes, 'GET /api/tickets/9': () => apiError(404, 'not_found', 'Không tìm thấy ticket') })
    renderApp('/tickets/9?box=closed')

    expect(await screen.findByText('Không tìm thấy ticket')).toBeTruthy()
    expect(screen.getByRole('link', { name: 'Về danh sách' }).getAttribute('href')).toBe('/?box=closed')
    expect(screen.queryByRole('button', { name: 'Thử lại' })).toBeNull()
  })

  it('lỗi khác thì vẫn thử lại được', async () => {
    mockApi({ ...routes, 'GET /api/tickets/9': () => apiError(500, 'internal', 'Lỗi máy chủ') })
    renderApp('/tickets/9')

    expect(await screen.findByRole('button', { name: 'Thử lại' })).toBeTruthy()
  })

  it('đầu trang hiện thời gian chờ của ticket cần trả lời', async () => {
    const createdAt = new Date(Date.now() - 9 * 60_000).toISOString()
    mockApi({ ...routes, 'GET /api/tickets/1/messages': () => json({ messages: [makeMessage({ createdAt })] }) })
    renderApp('/tickets/1')

    expect(await screen.findByText('chờ 9 phút')).toBeTruthy()
  })
})
