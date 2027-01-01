import { expect, test, type Page } from '@playwright/test'
import { conversation, createTicket, reply, replyBox, ticketLink } from './helpers'

test('đóng, tìm lại và mở lại ticket', async ({ page, request }) => {
  const ticket = await createTicket(request, 'đóng mở')
  await page.goto(`/tickets/${ticket.id}`)

  const header = page.getByRole('main')
  await header.getByRole('button', { name: 'Đóng ticket' }).click()
  await expect(header.getByText('Ticket đã đóng nên không thể trả lời.')).toBeVisible()
  await expect(replyBox(page)).toHaveCount(0)

  // A closed ticket is no longer in the default box, but searching all tickets finds it.
  const search = page.getByRole('searchbox', { name: 'Tìm trong hộp này' })
  await search.fill(ticket.email)
  await expect(page.getByText('Không tìm thấy ticket')).toBeVisible()
  await page.getByRole('link', { name: 'Tìm trong tất cả ticket' }).click()
  await expect(ticketLink(page, ticket)).toContainText('Đã đóng')
  await search.fill(`không có ai ${ticket.name}`)
  await expect(ticketLink(page, ticket)).toHaveCount(0)

  await header.getByRole('button', { name: 'Mở lại' }).click()
  await expect(replyBox(page)).toBeVisible()
  await search.fill(ticket.name)
  await expect(ticketLink(page, ticket)).toContainText('Cần trả lời')
})

// Checks the page and every scrolling area, because the inbox scrolls inside its regions.
async function expectNoSidewaysScroll(page: Page) {
  const wide = await page.evaluate(() =>
    [...document.querySelectorAll('*')]
      .filter((element) => {
        const scrolls = element === document.documentElement || /auto|scroll/.test(getComputedStyle(element).overflowX)
        return scrolls && element.scrollWidth > element.clientWidth
      })
      .map((element) => `${element.tagName} ${element.className}`),
  )
  expect(wide).toEqual([])
}

test.describe('điện thoại 375x812', () => {
  test.use({ viewport: { width: 375, height: 812 }, hasTouch: true, isMobile: true })

  test('đọc và trả lời được, không cuộn ngang', async ({ page, request }) => {
    // A long unbroken word is what usually pushes a narrow layout sideways.
    const ticket = await createTicket(request, 'điện thoại', `Mã đơn của mình là ${'DH2701ABCDEFGH'.repeat(8)}`)
    await page.goto(`/?q=${encodeURIComponent(ticket.name)}`)
    await expectNoSidewaysScroll(page)

    await ticketLink(page, ticket).tap()
    await expect(conversation(page).getByText(ticket.body)).toBeInViewport()
    await expectNoSidewaysScroll(page)

    const answer = 'Shop nhận được mã đơn rồi ạ.'
    await reply(page, answer)
    await expect(conversation(page).getByText(answer)).toBeInViewport()
    await expect(page.getByRole('button', { name: 'Gửi trả lời' })).toBeInViewport({ ratio: 1 })
    await expectNoSidewaysScroll(page)
  })
})
