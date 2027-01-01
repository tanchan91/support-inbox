import { expect, test } from '@playwright/test'
import { createTicket, expectNoSidewaysScroll, reply } from './helpers'

const today = () => new Intl.DateTimeFormat('en-CA', { timeZone: 'Asia/Ho_Chi_Minh' }).format(new Date())

test('ticket vừa trả lời được tính vào hôm nay', async ({ page, request }) => {
  const answered = async () => {
    const response = await request.get('/api/reports/first-response?days=7&channel=web')
    expect(response.ok()).toBe(true)
    const { report } = await response.json()
    expect(report.days).toHaveLength(7)
    return report.days.at(-1) as { date: string; answered: number; medianSeconds: number | null }
  }
  const before = await answered()
  const ticket = await createTicket(request, 'báo cáo')
  await page.goto(`/tickets/${ticket.id}`)
  await reply(page, 'Shop chào bạn ạ.')
  // Other tests may be answering tickets too, so only the direction is certain.
  await expect.poll(async () => (await answered()).answered).toBeGreaterThan(before.answered)
  const after = await answered()
  expect(after.date).toBe(today())
  expect(after.medianSeconds).not.toBeNull()

  await page.getByRole('link', { name: 'Thời gian phản hồi' }).click()
  await page.getByRole('button', { name: '7 ngày' }).click()
  await page.getByRole('button', { name: /^Lọc theo kênh:/ }).click()
  await page.getByRole('menuitemradio', { name: 'Web', exact: true }).click()
  await expect(page).toHaveURL(/\/reports\?days=7&channel=web$/)
  const byDay = page.getByRole('region', { name: 'Trung vị theo ngày' })
  await byDay.getByText('Xem số liệu từng ngày').click()
  await expect(byDay.getByRole('row')).toHaveCount(8)
})

test.describe('điện thoại 375x812', () => {
  test.use({ viewport: { width: 375, height: 812 }, hasTouch: true, isMobile: true })

  test('báo cáo 90 ngày không cuộn ngang', async ({ page }) => {
    await page.goto('/reports?days=90')
    await page.getByText('Xem số liệu từng ngày').tap()
    await expect(page.getByRole('region', { name: 'Theo kênh' })).toBeVisible()
    await expectNoSidewaysScroll(page)
  })
})
