import { act, screen, waitFor, within } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import type { AiDraft, Message, Ticket } from '../../api/types'
import { FakeWebSocket } from '../../test/fakeWebSocket'
import { apiError, json, makeMessage, makeTicket, mockApi, renderApp, user } from '../../test/utils'

type SendBody = { clientMessageId: string; body: string; draftId?: number }

const BODY = 'Chào bạn, đơn nội thành giao trong 1-2 ngày.'

function makeDraft(overrides: Partial<AiDraft> = {}): AiDraft {
  return {
    id: 10,
    status: 'ready',
    body: BODY,
    reason: null,
    note: null,
    error: null,
    sources: [{ id: 'giao-hang#1', title: 'Giao hàng', heading: 'Thời gian', body: 'Nội thành <b>1-2 ngày</b>.' }],
    createdAt: '2027-01-01T08:00:05Z',
    ...overrides,
  }
}

type Options = { draft?: AiDraft | null; failures?: number; ticket?: Ticket; routes?: Parameters<typeof mockApi>[0] }

function setup({ draft = makeDraft(), failures = 0, ticket = makeTicket(), routes = {} }: Options = {}) {
  const server = { draft, ticket, sent: [] as SendBody[], calls: [] as string[] }
  const messages: Message[] = [makeMessage()]
  const second = makeTicket({ id: 2, customerName: 'Khách B', subject: 'Hỏi hoá đơn' })
  mockApi({
    'GET /api/auth/me': () => json({ user }),
    'GET /api/tickets': () => json({ tickets: [server.ticket, second], nextCursor: null }),
    'GET /api/tickets/1': () => json({ ticket: server.ticket }),
    'GET /api/tickets/1/messages': () => json({ messages }),
    'GET /api/tickets/2': () => json({ ticket: second }),
    'GET /api/tickets/2/messages': () => json({ messages: [] }),
    'GET /api/tickets/2/draft': () => json({ draft: null }),
    'GET /api/tickets/1/draft': () => {
      server.calls.push('GET')
      return json({ draft: server.draft })
    },
    'POST /api/tickets/1/draft': () => {
      server.calls.push('POST')
      server.draft = makeDraft({ id: 11, status: 'pending', body: null, sources: [] })
      return json({ draft: server.draft }, 202)
    },
    'DELETE /api/tickets/1/draft': (_body, url) => {
      server.calls.push(`DELETE ${url.search}`)
      server.draft = null
      return new Response(null, { status: 204 })
    },
    'POST /api/tickets/1/messages': (body) => {
      server.sent.push(body as SendBody)
      if (server.sent.length <= failures) return apiError(500, 'internal', 'Lỗi máy chủ')
      server.draft = null
      return json({ message: makeMessage({ id: 'm2', direction: 'outbound' }) }, 201)
    },
    ...routes,
  })
  return { server, actions: renderApp('/tickets/1') }
}

const card = () => screen.findByRole('region', { name: 'Nháp của AI' })
const queryCard = () => screen.queryByRole('region', { name: 'Nháp của AI' })
const replyBox = () => screen.getByLabelText<HTMLTextAreaElement>('Nội dung trả lời')
const button = (name: string) => screen.getByRole('button', { name })
const changed = () => act(() => FakeWebSocket.last.receive({ type: 'ticket.changed', ticketId: 1 }))

describe('nháp của AI', () => {
  it('dùng nháp chép vào ô soạn, giữ nguồn, và gửi kèm draftId sau khi sửa và đổi ticket', async () => {
    const { server, actions } = setup()
    await card()
    await actions.click(button('Dùng nháp'))

    expect(replyBox().value).toBe(BODY)
    expect(document.activeElement).toBe(replyBox())
    expect(queryCard()).toBeNull()
    expect(server.sent).toHaveLength(0)
    expect(screen.getByRole('region', { name: 'Nguồn của nháp đang sửa' })).toBeTruthy()

    await actions.type(replyBox(), ' Cảm ơn bạn.')
    await actions.click(screen.getByRole('link', { name: /Khách B/ }))
    await screen.findByRole('heading', { name: 'Hỏi hoá đơn' })
    await actions.click(screen.getByRole('link', { name: /Khách A/ }))
    expect(replyBox().value).toBe(`${BODY} Cảm ơn bạn.`)

    await actions.click(button('Gửi trả lời'))
    await waitFor(() => expect(replyBox().value).toBe(''))
    expect(server.sent[0].draftId).toBe(10)
    expect(screen.queryByRole('region', { name: 'Nguồn của nháp đang sửa' })).toBeNull()
    expect(queryCard()).toBeNull()
  })

  it('xoá trống ô soạn thì bỏ draftId và nháp hiện lại', async () => {
    const { server, actions } = setup()
    await card()
    await actions.click(button('Dùng nháp'))
    await actions.clear(replyBox())

    expect(await card()).toBeTruthy()
    await actions.type(replyBox(), 'Tự viết')
    await actions.click(button('Gửi trả lời'))
    await waitFor(() => expect(server.sent).toHaveLength(1))
    expect(server.sent[0]).not.toHaveProperty('draftId')
  })

  it('ô soạn đang có chữ thì hỏi trước khi thay', async () => {
    const { actions } = setup()
    await card()
    await actions.type(replyBox(), 'Đang viết dở')
    await actions.click(button('Dùng nháp'))

    expect(replyBox().value).toBe('Đang viết dở')
    expect(document.activeElement).toBe(button('Giữ lại'))
    await actions.keyboard('{Escape}')
    expect(document.activeElement).toBe(button('Dùng nháp'))

    await actions.click(button('Dùng nháp'))
    await actions.click(button('Thay bằng nháp'))
    expect(replyBox().value).toBe(BODY)
  })

  it.each([false, true])('gửi lỗi thì thử lại đúng payload cũ, gồm draftId (có nháp mới hơn: %s)', async (hasNewer) => {
    const { server, actions } = setup({ failures: 1 })
    await card()
    await actions.click(button('Dùng nháp'))
    await actions.click(button('Gửi trả lời'))
    await screen.findByText('Lỗi máy chủ')
    // A newer draft arriving in between must not change what is retried.
    if (hasNewer) {
      server.draft = makeDraft({ id: 12, body: 'Nháp mới' })
      await changed()
      await screen.findByText('Nháp mới')
    }

    await actions.click(button('Thử lại'))
    await waitFor(() => expect(server.sent).toHaveLength(2))
    expect(server.sent[1]).toEqual(server.sent[0])
    expect(server.sent.map((item) => item.draftId)).toEqual([10, 10])
  })

  it('nguồn bấm để xem nguyên đoạn, dạng chữ thuần', async () => {
    // Newer browsers return a promise from scrollIntoView.
    Element.prototype.scrollIntoView = () => Promise.resolve()
    const { actions } = setup()
    const draft = await card()
    const source = within(draft).getByRole('button', { name: /Giao hàng · Thời gian/ })
    expect(source.getAttribute('aria-expanded')).toBe('false')

    await actions.click(source)

    const passage = within(draft).getByRole('region', { name: 'Giao hàng, Thời gian' })
    expect(passage.textContent).toContain('Nội thành <b>1-2 ngày</b>.')
    expect(passage.querySelector('b')).toBeNull()
    await actions.click(source)
    expect(within(draft).queryByRole('region')).toBeNull()
  })

  it.each([
    ['no_source', 'Không có tài liệu nào trả lời được câu này.'],
    ['needs_account', 'Cần tra tài khoản hoặc đơn hàng của khách.'],
    ['complaint', 'Khách đang phàn nàn, nên để người trả lời.'],
    ['other', 'AI không tự trả lời được câu này.'],
  ] as const)('cần người (%s): có lý do, ghi chú, không có nút dùng', async (reason, text) => {
    setup({ draft: makeDraft({ status: 'handoff', body: null, reason, note: 'Kiểm tra đơn', sources: [] }) })
    const draft = await card()
    expect(within(draft).getByText(text)).toBeTruthy()
    expect(within(draft).getByText('Ghi chú: Kiểm tra đơn')).toBeTruthy()
    expect(within(draft).queryByRole('button', { name: 'Dùng nháp' })).toBeNull()
  })

  it.each([
    ['quota', /hết lượt gọi AI miễn phí/],
    ['unavailable', /Dịch vụ AI không phản hồi/],
  ] as const)('lỗi %s nói đúng lý do và thử lại được', async (error, text) => {
    const { server, actions } = setup({ draft: makeDraft({ status: 'failed', body: null, error, sources: [] }) })
    expect(within(await card()).getByText(text)).toBeTruthy()
    await actions.click(button('Thử lại'))
    expect(await screen.findByText('AI đang soạn nháp…')).toBeTruthy()
    expect(server.calls).toContain('POST')
  })

  it('soạn lại chuyển sang đang soạn, rồi hiện nháp mới theo sự kiện mà không cướp focus', async () => {
    const { server, actions } = setup()
    await card()
    await actions.click(button('Soạn lại'))
    expect(await screen.findByText('AI đang soạn nháp…')).toBeTruthy()
    expect(queryCard()).toBeNull()
    await waitFor(() => expect(document.activeElement).toBe(replyBox()))

    await actions.type(replyBox(), 'abc')
    server.draft = makeDraft({ id: 11, body: 'Nháp thứ hai' })
    await changed()

    expect(await screen.findByText('Nháp thứ hai')).toBeTruthy()
    expect(document.activeElement).toBe(replyBox())
    expect(replyBox().value).toBe('abc')
    expect(screen.getByText(/AI đã soạn xong nháp/).getAttribute('role')).toBe('status')
  })

  it.each(['ready', 'resync'] as const)('%s tải lại nháp', async (type) => {
    const { server } = setup({ draft: null })
    await waitFor(() => expect(server.calls).toContain('GET'))
    server.draft = makeDraft()
    await act(() => FakeWebSocket.last.receive({ type }))
    expect(await card()).toBeTruthy()
  })

  it('bỏ nháp thì thẻ biến mất', async () => {
    const { server, actions } = setup()
    await card()
    await actions.click(button('Bỏ'))
    await waitFor(() => expect(queryCard()).toBeNull())
    expect(server.calls).toContain('DELETE ?draftId=10')
  })

  it('đang soạn vẫn bỏ được, kèm draftId, và focus về ô soạn', async () => {
    const { server, actions } = setup({ draft: makeDraft({ status: 'pending', body: null, sources: [] }) })
    await screen.findByText('AI đang soạn nháp…')

    await actions.click(button('Bỏ'))

    await waitFor(() => expect(screen.queryByText('AI đang soạn nháp…')).toBeNull())
    expect(server.calls).toContain('DELETE ?draftId=10')
    await waitFor(() => expect(document.activeElement).toBe(replyBox()))
  })

  it('bỏ lúc đang soạn mà lỗi thì báo dưới dòng chờ', async () => {
    const { actions } = setup({
      draft: makeDraft({ status: 'pending', body: null, sources: [] }),
      routes: { 'DELETE /api/tickets/1/draft': () => apiError(500, 'internal', 'Lỗi máy chủ') },
    })
    await screen.findByText('AI đang soạn nháp…')
    await actions.click(button('Bỏ'))
    expect(await screen.findByText('Lỗi máy chủ')).toBeTruthy()
    expect(screen.getByText('AI đang soạn nháp…')).toBeTruthy()
  })

  it('bỏ nháp lỗi thì báo tại thẻ và thử lại được', async () => {
    let fail = true
    const { actions } = setup({
      routes: {
        'DELETE /api/tickets/1/draft': () =>
          fail ? apiError(500, 'internal', 'Lỗi máy chủ') : new Response(null, { status: 204 }),
      },
    })
    await card()
    await actions.click(button('Bỏ'))
    expect(await within(await card()).findByText('Lỗi máy chủ')).toBeTruthy()

    fail = false
    await actions.click(button('Thử lại'))
    await waitFor(() => expect(screen.queryByText('Lỗi máy chủ')).toBeNull())
  })

  it('thử soạn lại bị lỗi thì thẻ lỗi chỉ có một nút "Thử lại"', async () => {
    const { actions } = setup({
      draft: makeDraft({ status: 'failed', body: null, error: 'unavailable', sources: [] }),
      routes: { 'POST /api/tickets/1/draft': () => apiError(500, 'internal', 'Lỗi máy chủ') },
    })
    await card()
    await actions.click(button('Thử lại'))
    expect(await screen.findByText('Lỗi máy chủ')).toBeTruthy()
    expect(screen.getAllByRole('button', { name: 'Thử lại' })).toHaveLength(1)
  })

  it('409 ticket_not_open chỉ tải lại', async () => {
    const { server, actions } = setup({
      routes: {
        'POST /api/tickets/1/draft': () => {
          server.ticket = makeTicket({ status: 'pending' })
          return apiError(409, 'ticket_not_open', 'Ticket không cần trả lời')
        },
      },
    })
    await card()
    await actions.click(button('Soạn lại'))
    await waitFor(() => expect(queryCard()).toBeNull())
    expect(screen.queryByText('Ticket không cần trả lời')).toBeNull()
  })

  it('không có gì để hiện thì không hiện gì', async () => {
    const { server } = setup({ draft: null })
    await waitFor(() => expect(server.calls).toContain('GET'))
    expect(queryCard()).toBeNull()
    expect(screen.queryByText(/AI/)).toBeNull()
  })

  it('ticket chờ khách thì không hỏi nháp', async () => {
    const { server } = setup({ ticket: makeTicket({ status: 'pending' }) })
    await screen.findByRole('log')
    expect(server.calls).toEqual([])
    expect(queryCard()).toBeNull()
  })
})
