import { screen, waitFor, within } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import type { Ticket } from '../../api/types'
import { apiError, json, makeTicket, mockApi, renderApp, user } from '../../test/utils'

const location = () => screen.getByTestId('location').textContent
const list = () => screen.getByRole('region', { name: 'Danh sách ticket' })
const topicFilter = () => within(list()).getByRole('button', { name: /^Lọc theo chủ đề:/ })
const urgentFilter = () => within(list()).getByRole('button', { name: 'Chỉ ticket gấp' })

// Fake backend with one ticket; save decides what PATCH answers.
function mockTicket(initial: Partial<Ticket> = {}, save?: () => Response) {
  let ticket = makeTicket(initial)
  const queries: string[] = []
  const changes: unknown[] = []
  mockApi({
    'GET /api/auth/me': () => json({ user }),
    'GET /api/tickets': (_body, url) => {
      if (!url.searchParams.has('customerEmail')) queries.push(url.search)
      return json({ tickets: [ticket], nextCursor: null })
    },
    'GET /api/tickets/1': () => json({ ticket }),
    'GET /api/tickets/1/messages': () => json({ messages: [] }),
    'PATCH /api/tickets/1/labels': (body) => {
      changes.push(body)
      if (save) return save()
      const change = body as { topic?: Ticket['topic']; urgent?: boolean }
      ticket = {
        ...ticket,
        ...change,
        ...(change.topic !== undefined && { topicBy: 'agent' }),
        ...(change.urgent !== undefined && { urgentBy: 'agent' }),
      }
      return json({ ticket })
    },
  })
  return { queries, changes }
}

const panel = () => screen.findByRole('complementary', { name: 'Thông tin khách' })

describe('lọc theo nhãn', () => {
  it('bộ lọc nằm trên URL và trong request, giữ khi đổi hộp, và bỏ được', async () => {
    const { queries } = mockTicket()
    const actions = renderApp('/')
    await screen.findByRole('link', { name: /Khách A/ })

    await actions.click(topicFilter())
    await actions.click(screen.getByRole('menuitemradio', { name: 'Giao hàng' }))
    await actions.click(urgentFilter())

    expect(location()).toBe('/?topic=shipping&urgent=1')
    await waitFor(() => expect(queries).toContain('?status=open&topic=shipping&urgent=true'))
    expect(urgentFilter().getAttribute('aria-pressed')).toBe('true')
    expect(topicFilter().textContent).toContain('Giao hàng')

    await actions.click(screen.getByRole('link', { name: /Đã đóng/ }))
    await waitFor(() => expect(queries).toContain('?status=closed&topic=shipping&urgent=true'))
    await actions.click(screen.getByRole('link', { name: /Khách A/ }))
    expect(location()).toBe('/tickets/1?topic=shipping&urgent=1&box=closed')

    await actions.click(urgentFilter())
    await actions.click(topicFilter())
    await actions.click(screen.getByRole('menuitemradio', { name: 'Tất cả chủ đề' }))
    expect(location()).toBe('/tickets/1?box=closed')
    await waitFor(() => expect(queries).toContain('?status=closed'))
  })

  it('bỏ qua giá trị lạ trên URL', async () => {
    const { queries } = mockTicket()
    renderApp('/?topic=xyz&urgent=yes')

    await screen.findByRole('link', { name: /Khách A/ })
    expect(queries).toEqual(['?status=open'])
  })

  it.each(['/?topic=none', '/?box=closed&q=an&urgent=1'])(
    'danh sách rỗng vì bộ lọc thì nói rõ và có nút "Bỏ lọc" (%s)',
    async (path) => {
      mockApi({
        'GET /api/auth/me': () => json({ user }),
        'GET /api/tickets': () => json({ tickets: [], nextCursor: null }),
      })
      const actions = renderApp(path)

      expect(await screen.findByText('Không có ticket khớp bộ lọc')).toBeTruthy()
      expect(screen.queryByText('Đã trả lời hết')).toBeNull()

      await actions.click(screen.getByRole('button', { name: 'Bỏ lọc' }))
      expect(location()).not.toMatch(/topic|urgent/)
      expect(screen.queryByRole('button', { name: 'Bỏ lọc' })).toBeNull()
    },
  )
})

describe('nhãn ticket', () => {
  it('ticket gấp có nhãn ở danh sách và đầu trang', async () => {
    mockTicket({ topic: 'payment', topicBy: 'ai', urgent: true, urgentBy: 'ai' })
    renderApp('/tickets/1')

    await screen.findByRole('region', { name: 'Danh sách ticket' })
    const row = await within(list()).findByRole('link', { name: /Khách A/ })
    expect(within(row).getByText('Gấp')).toBeTruthy()
    expect(within(row).getByText('Thanh toán')).toBeTruthy()
    expect(within(row).getByText('Web')).toBeTruthy()
    const header = (await screen.findByRole('heading', { name: 'Không đăng nhập được' })).closest('header')!
    expect(within(header).getByText('Gấp')).toBeTruthy()
  })

  it('sửa chủ đề thì gửi PATCH, hiện kết quả và mất "AI chọn"', async () => {
    const { changes } = mockTicket({ topic: 'payment', topicBy: 'ai' })
    const actions = renderApp('/tickets/1')
    const area = await panel()
    expect(within(area).getByText('AI chọn')).toBeTruthy()

    await actions.click(within(area).getByRole('button', { name: 'Chủ đề: Thanh toán' }))
    await actions.click(screen.getByRole('menuitemradio', { name: 'Đổi trả' }))

    expect(await within(area).findByRole('button', { name: 'Chủ đề: Đổi trả' })).toBeTruthy()
    expect(within(area).queryByText('AI chọn')).toBeNull()
    expect(changes).toEqual([{ topic: 'returns' }])
    expect(await within(list()).findByText('Đổi trả')).toBeTruthy()
  })

  it('chọn lại nhãn của AI là xác nhận; chọn lại nhãn đã của nhân viên thì không gửi', async () => {
    const { changes } = mockTicket({ status: 'closed', urgent: true, urgentBy: 'ai' })
    const actions = renderApp('/tickets/1?box=closed')
    const area = await panel()
    const choose = async () => {
      await actions.click(within(area).getByRole('button', { name: 'Mức độ: Gấp' }))
      await actions.click(screen.getByRole('menuitemradio', { name: 'Gấp' }))
    }

    await choose()
    await waitFor(() => expect(within(area).queryByText('AI chọn')).toBeNull())
    await choose()

    expect(changes).toEqual([{ urgent: true }])
  })

  it('chưa ai đánh giá thì nói vậy, và nhân viên chốt được là không gấp', async () => {
    const { changes } = mockTicket()
    const actions = renderApp('/tickets/1')
    const area = await panel()

    await actions.click(within(area).getByRole('button', { name: 'Mức độ: Chưa đánh giá' }))
    await actions.click(screen.getByRole('menuitemradio', { name: 'Bình thường' }))

    expect(await within(area).findByRole('button', { name: 'Mức độ: Bình thường' })).toBeTruthy()
    expect(changes).toEqual([{ urgent: false }])
  })

  it('lưu lỗi thì trở về nhãn cũ và báo bằng toast', async () => {
    const { changes } = mockTicket({ topic: 'payment', topicBy: 'ai' }, () =>
      apiError(500, 'internal', 'Lỗi máy chủ'),
    )
    const actions = renderApp('/tickets/1')
    const area = await panel()

    await actions.click(within(area).getByRole('button', { name: 'Chủ đề: Thanh toán' }))
    await actions.click(screen.getByRole('menuitemradio', { name: 'Khác' }))

    expect(await screen.findByText('Lỗi máy chủ')).toBeTruthy()
    expect(within(area).getByRole('button', { name: 'Chủ đề: Thanh toán' })).toBeTruthy()
    expect(within(area).getByText('AI chọn')).toBeTruthy()
    expect(changes).toEqual([{ topic: 'other' }])
  })
})
