import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import type { FirstResponseReport, FirstResponseStats } from '../../api/types'
import { stubMatchMedia } from '../../test/matchMedia'
import { apiError, json, mockApi, renderApp, user } from '../../test/utils'
import { formatShortDay } from './day'
import { durationTicks, formatDuration } from './duration'

const none: FirstResponseStats = { tickets: 0, answered: 0, medianSeconds: null, p90Seconds: null }

const report: FirstResponseReport = {
  total: { tickets: 12, answered: 9, medianSeconds: 720, p90Seconds: 5400 },
  days: [
    { date: '2027-01-08', tickets: 7, answered: 7, medianSeconds: 600, p90Seconds: 5400 },
    { date: '2027-01-09', ...none },
    { date: '2027-01-10', tickets: 5, answered: 2, medianSeconds: 900, p90Seconds: 1200 },
  ],
  channels: [
    { channel: 'web', tickets: 10, answered: 9, medianSeconds: 720, p90Seconds: 5400 },
    { channel: 'zalo', tickets: 2, answered: 0, medianSeconds: null, p90Seconds: null },
  ],
}

function open(path: string, respond: (url: URL) => Response = () => json({ report })) {
  const urls: string[] = []
  mockApi({
    'GET /api/auth/me': () => json({ user }),
    'GET /api/tickets': () => json({ tickets: [], nextCursor: null }),
    'GET /api/reports/first-response': (_body, url) => {
      urls.push(url.search)
      return respond(url)
    },
  })
  return { actions: renderApp(path), urls }
}

const location = () => screen.getByTestId('location').textContent

describe('báo cáo thời gian phản hồi', () => {
  it('hiện số tổng, biểu đồ và bảng theo kênh', async () => {
    const { actions } = open('/reports')
    const channels = await screen.findByRole('region', { name: 'Theo kênh' })

    expect(screen.getByText('1 giờ 30 phút', { selector: 'dd' })).toBeTruthy()
    expect(screen.getByText('Chưa có trả lời').nextElementSibling?.textContent).toBe('3')
    expect(within(channels).getByRole('row', { name: 'Zalo – – 0/2' })).toBeTruthy()
    // The list of the inbox makes room for the report.
    expect(screen.queryByRole('region', { name: 'Danh sách ticket' })).toBeNull()

    const days = screen.getAllByTestId('day')
    expect(days.map((day) => day.childElementCount)).toEqual([1, 0, 1])
    fireEvent.pointerEnter(days[2])
    expect(screen.getByText('Đã trả lời 2/5 ticket')).toBeTruthy()

    await actions.click(screen.getByText('Xem số liệu từng ngày'))
    const rows = within(screen.getByRole('region', { name: 'Trung vị theo ngày' })).getAllByRole('row')
    expect(rows[1].textContent).toContain('15 phút')
  })

  it('đổi khoảng thời gian và kênh, giữ trên URL', async () => {
    const { actions, urls } = open('/reports')
    await screen.findByRole('region', { name: 'Theo kênh' })
    await actions.click(screen.getByRole('button', { name: '7 ngày' }))
    await actions.click(screen.getByRole('button', { name: 'Lọc theo kênh: Tất cả kênh' }))
    await actions.click(await screen.findByRole('menuitemradio', { name: 'Zalo' }))

    await waitFor(() => expect(urls.at(-1)).toBe('?days=7&channel=zalo'))
    expect(urls[0]).toBe('?days=30')
    expect(location()).toBe('/reports?days=7&channel=zalo')
  })

  it('bỏ qua tham số lạ trên URL', async () => {
    const { urls } = open('/reports?days=5000&channel=$ne')
    await screen.findByRole('region', { name: 'Theo kênh' })
    expect(urls).toEqual(['?days=30'])
  })

  it('về hộp thư thì không mang theo tham số của báo cáo', async () => {
    const { actions } = open('/reports?days=7&channel=web')
    const report = await screen.findByRole('link', { name: 'Thời gian phản hồi' })
    expect(report.getAttribute('aria-current')).toBe('page')
    const box = await screen.findByRole('link', { name: 'Chờ khách, 1' })
    expect(box.getAttribute('aria-current')).toBeNull()

    await actions.click(box)
    expect(location()).toBe('/?box=pending')
    expect(await screen.findByRole('region', { name: 'Danh sách ticket' })).toBeTruthy()
  })

  it('nói rõ khi chưa có ticket và khi lỗi', async () => {
    let broken = true
    const { actions } = open('/reports', () =>
      broken
        ? apiError(500, 'internal', 'Có lỗi xảy ra, vui lòng thử lại')
        : json({ report: { total: none, days: [], channels: [] } }),
    )
    const retry = await screen.findByRole('button', { name: 'Thử lại' })
    broken = false
    await actions.click(retry)
    expect(await screen.findByText('Chưa có ticket mới trong khoảng này')).toBeTruthy()
  })

  it('trên điện thoại vẫn mở được menu', async () => {
    stubMatchMedia({ width: 375 })
    const { actions } = open('/reports')
    await actions.click(await screen.findByRole('button', { name: 'Mở menu' }))
    await actions.click(await screen.findByRole('link', { name: 'Cần trả lời, 3' }))
    expect(location()).toBe('/')
  })
})

describe('thời lượng và ngày', () => {
  it('dùng tối đa hai đơn vị', () => {
    const cases: [number, string][] = [
      [20, 'dưới 1 phút'],
      [3599, '1 giờ'],
      [5400, '1 giờ 30 phút'],
      [86_399, '1 ngày'],
      [100_000, '1 ngày 4 giờ'],
    ]
    for (const [seconds, text] of cases) expect(formatDuration(seconds)).toBe(text)
  })

  it('chia trục theo mốc tròn và luôn cao hơn số lớn nhất', () => {
    expect(durationTicks(900)).toEqual([0, 300, 600, 900])
    expect(durationTicks(0)).toEqual([0, 60])
    for (const max of [1, 61, 5000, 90_000, 5_000_000, 50_000_000]) {
      const ticks = durationTicks(max)
      expect(ticks.at(-1)).toBeGreaterThanOrEqual(max)
      expect(ticks.length).toBeLessThanOrEqual(5)
    }
  })

  it('đọc ngày theo lịch, không theo UTC', () => {
    expect(formatShortDay('2027-01-31')).toBe('31/1')
  })
})
