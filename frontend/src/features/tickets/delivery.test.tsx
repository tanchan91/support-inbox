import { screen, waitFor, within } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import type { Delivery, Message } from '../../api/types'
import { apiError, json, makeMessage, makeTicket, mockApi, renderApp, user } from '../../test/utils'

const outbound = (id: string, delivery?: Delivery, body = id) =>
  makeMessage({ id, direction: 'outbound', authorName: 'Nhân viên A', body, delivery })

function mockTicket(messages: Message[], extra: Parameters<typeof mockApi>[0] = {}) {
  mockApi({
    'GET /api/auth/me': () => json({ user }),
    'GET /api/tickets': () => json({ tickets: [makeTicket()], nextCursor: null }),
    'GET /api/tickets/1': () => json({ ticket: makeTicket() }),
    'GET /api/tickets/1/messages': () => json({ messages }),
    ...extra,
  })
}

const log = () => screen.findByRole('log', { name: 'Tin nhắn' })

describe('trạng thái gửi', () => {
  it('"Đã gửi" chỉ ở tin gửi đi mới nhất, tin lỗi luôn hiện lý do', async () => {
    mockTicket([
      outbound('m1', { status: 'failed', error: 'rejected' }),
      outbound('m2', { status: 'failed', error: 'unreachable' }),
      outbound('m3', { status: 'sent' }),
      outbound('m4', { status: 'sent' }),
      outbound('m5'),
    ])
    renderApp('/tickets/1')
    const messages = await log()

    expect(within(messages).getByText(/Địa chỉ nhận từ chối thư/)).toBeTruthy()
    expect(within(messages).getByText(/Không kết nối được máy chủ thư/)).toBeTruthy()
    expect(within(messages).getAllByRole('button', { name: 'Gửi lại' })).toHaveLength(2)
    // The newest outbound message has no delivery, so older "sent" ones stay quiet.
    expect(within(messages).queryByText('Đã gửi')).toBeNull()
  })

  it('hiện đang gửi, đã gửi và kênh chưa kết nối', async () => {
    mockTicket([
      outbound('m1', { status: 'unsupported' }),
      outbound('m2', { status: 'unsupported' }),
      outbound('m3', { status: 'pending' }),
      outbound('m4', { status: 'sent' }),
    ])
    renderApp('/tickets/1')
    const messages = await log()

    expect(within(messages).getAllByText('Chưa gửi ra ngoài: kênh này chưa được kết nối')).toHaveLength(1)
    expect(within(messages).getByText('Đang gửi…')).toBeTruthy()
    expect(within(messages).getByText('Đã gửi')).toBeTruthy()
    expect(screen.getByText('Email do khách tự nhập, chưa xác minh')).toBeTruthy()
  })

  it('gửi lại thì tin chuyển sang đang gửi', async () => {
    const messages = [outbound('m1', { status: 'failed', error: 'unreachable' })]
    mockTicket(messages, {
      'POST /api/tickets/1/messages/m1/retry': () => {
        messages[0] = outbound('m1', { status: 'pending' })
        return json({ message: messages[0] })
      },
    })
    const actions = renderApp('/tickets/1')

    await actions.click(await screen.findByRole('button', { name: 'Gửi lại' }))

    expect(await screen.findByText('Đang gửi…')).toBeTruthy()
    expect(screen.queryByRole('button', { name: 'Gửi lại' })).toBeNull()
  })

  it('409 not_retryable chỉ tải lại, lỗi khác thì báo', async () => {
    let status: Delivery = { status: 'failed', error: 'rejected' }
    let code = 'internal'
    const messages = () => [outbound('m1', status)]
    mockTicket([], {
      'GET /api/tickets/1/messages': () => json({ messages: messages() }),
      'POST /api/tickets/1/messages/m1/retry': () => {
        if (code === 'internal') return apiError(500, code, 'Lỗi máy chủ')
        status = { status: 'sent' }
        return apiError(409, code, 'Tin không ở trạng thái gửi lỗi')
      },
    })
    const actions = renderApp('/tickets/1')

    await actions.click(await screen.findByRole('button', { name: 'Gửi lại' }))
    expect(await screen.findByText('Lỗi máy chủ')).toBeTruthy()

    code = 'not_retryable'
    await actions.click(screen.getByRole('button', { name: 'Gửi lại' }))
    expect(await screen.findByText('Đã gửi')).toBeTruthy()
    expect(screen.queryByText('Tin không ở trạng thái gửi lỗi')).toBeNull()
  })

  it.each([
    ['pending', 'Đã lưu trả lời, đang gửi cho khách'],
    ['sent', 'Đã gửi trả lời'],
    ['unsupported', 'Đã lưu trả lời, chưa gửi ra ngoài'],
  ] as const)('trả lời xong với trạng thái %s thì toast nói đúng', async (status, text) => {
    const messages = [makeMessage()]
    mockTicket(messages, {
      'POST /api/tickets/1/messages': () => {
        const message = outbound('m2', { status }, 'Chào bạn')
        messages.push(message)
        return json({ message }, 201)
      },
    })
    const actions = renderApp('/tickets/1')

    await actions.type(await screen.findByLabelText('Nội dung trả lời'), 'Chào bạn')
    await actions.click(screen.getByRole('button', { name: 'Gửi trả lời' }))

    const toasts = screen.getByRole('region', { name: /Thông báo/ })
    await waitFor(() => expect(within(toasts).getByText(text)).toBeTruthy())
  })
})
