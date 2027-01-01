import AxeBuilder from '@axe-core/playwright'
import { expect, test, type Page } from '@playwright/test'
import { conversation, createTicket, findTicketId, newCustomer, reply, sendChat, startChat, ticketLink } from './helpers'

async function expectNoSeriousViolations(page: Page) {
  const { violations } = await new AxeBuilder({ page }).analyze()
  const serious = violations
    .filter((violation) => violation.impact === 'serious' || violation.impact === 'critical')
    .map(({ id, nodes }) => ({ id, nodes: nodes.map((node) => `${node.target.join(' ')}: ${node.failureSummary}`) }))
  expect(serious).toEqual([])
}

for (const colorScheme of ['light', 'dark'] as const) {
  test.describe(`trợ năng, giao diện ${colorScheme === 'light' ? 'sáng' : 'tối'}`, () => {
    // Reduced motion: colours are measured on the final state, not halfway through an animation.
    test.use({ colorScheme, contextOptions: { reducedMotion: 'reduce' } })

    test.describe('chưa đăng nhập', () => {
      test.use({ storageState: { cookies: [], origins: [] } })

      test('trang đăng nhập', async ({ page }) => {
        await page.goto('/login')
        await expect(page.getByRole('button', { name: 'Đăng nhập' })).toBeVisible()
        await expectNoSeriousViolations(page)
      })
    })

    test('danh sách và hội thoại', async ({ page, request }) => {
      const ticket = await createTicket(request, 'trợ năng')
      await page.goto(`/?box=all&q=${encodeURIComponent(ticket.name)}`)
      await expect(ticketLink(page, ticket)).toBeVisible()
      // The labels are part of what is checked: the urgent badge and the topic, in the list and the conversation.
      const labelled = await request.patch(`/api/tickets/${ticket.id}/labels`, {
        data: { topic: 'shipping', urgent: true },
      })
      expect(labelled.ok()).toBe(true)
      await expect(ticketLink(page, ticket)).toContainText('Gấp')
      await expect(ticketLink(page, ticket)).toContainText('Giao hàng')
      await expectNoSeriousViolations(page)

      await ticketLink(page, ticket).click()
      await reply(page, 'Shop đã nhận được câu hỏi ạ.')
      await expect(conversation(page).getByText('Shop đã nhận được câu hỏi ạ.')).toBeVisible()
      await expectNoSeriousViolations(page)
    })

    test('báo cáo thời gian phản hồi', async ({ page, request }) => {
      await createTicket(request, 'trợ năng báo cáo')
      await page.goto('/reports')
      await page.getByText('Xem số liệu từng ngày').click()
      await expect(page.getByRole('region', { name: 'Theo kênh' })).toBeVisible()
      await expectNoSeriousViolations(page)
    })

    test('khung chat của khách', async ({ page, browser, request }) => {
      const customer = newCustomer('trợ năng chat')
      // The customer is a separate context: `page` stays the signed-in agent.
      const context = await browser.newContext({ storageState: { cookies: [], origins: [] }, colorScheme, reducedMotion: 'reduce' })
      const chat = await context.newPage()
      await chat.goto('/chat')
      await expect(chat.getByRole('button', { name: 'Bắt đầu trò chuyện' })).toBeVisible()
      await expectNoSeriousViolations(chat)

      await startChat(chat, customer)
      await sendChat(chat, 'Cho mình hỏi phí giao hàng ạ.')
      await page.goto(`/tickets/${await findTicketId(request, customer)}`)
      await reply(page, 'Phí giao là 25.000 đ ạ.')
      await expect(chat.getByRole('log').getByText('Phí giao là 25.000 đ ạ.')).toBeVisible()
      await expectNoSeriousViolations(chat)
      await context.close()
    })
  })
}
