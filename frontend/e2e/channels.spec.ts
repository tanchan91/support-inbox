import { expect, test, type APIRequestContext } from '@playwright/test'
import { randomUUID } from 'node:crypto'
import {
  conversation,
  createTicket,
  findTicketId,
  INBOUND_TOKEN,
  newCustomer,
  reply,
  replyBox,
  sendChat,
  startChat,
  ticketLink,
} from './helpers'

const MAILPIT_URL = process.env.MAILPIT_URL ?? 'http://localhost:8025'

test('web chat hai chiều, không ai phải tải lại trang', async ({ page, browser }) => {
  const customer = newCustomer('chat')
  // The agent is already waiting before the customer writes.
  await page.goto(`/?q=${encodeURIComponent(customer.name)}`)
  await expect(page.getByText('Không tìm thấy ticket')).toBeVisible()

  const customerContext = await browser.newContext({ storageState: { cookies: [], origins: [] } })
  const shop = await customerContext.newPage()
  await shop.goto('/demo')
  await shop.getByRole('button', { name: 'Mở khung chat hỗ trợ' }).click()
  const chat = shop.frameLocator('iframe[title="Khung chat hỗ trợ"]')
  await startChat(chat, customer)
  const question = 'Shop ơi, bát men tro còn hàng không?'
  await sendChat(chat, question)

  await expect(ticketLink(page, customer)).toBeVisible()
  await ticketLink(page, customer).click()
  await expect(conversation(page).getByText(question)).toBeVisible()

  const answer = `Dạ còn hàng ạ (${customer.name})`
  await reply(page, answer)
  await expect(chat.getByRole('log').getByText(answer)).toBeVisible()
  await customerContext.close()
})

const encodeWord = (text: string) => `=?UTF-8?B?${Buffer.from(text).toString('base64')}?=`

// The same kind of message as examples/email-demo.mjs sends.
async function sendEmail(request: APIRequestContext, from: { name: string; email: string }, subject: string, body: string) {
  const mail = [
    `From: ${encodeWord(from.name)} <${from.email}>`,
    'To: support@example.com',
    `Subject: ${encodeWord(subject)}`,
    `Date: ${new Date().toUTCString()}`,
    `Message-ID: <e2e-${randomUUID()}@example.com>`,
    'MIME-Version: 1.0',
    'Content-Type: text/plain; charset=UTF-8',
    'Content-Transfer-Encoding: base64',
    '',
    Buffer.from(body).toString('base64'),
    '',
  ].join('\r\n')
  const response = await request.post('/api/inbound/email', {
    headers: { 'Content-Type': 'message/rfc822', 'X-Inbound-Token': INBOUND_TOKEN },
    data: Buffer.from(mail),
  })
  expect(response.status()).toBe(202)
  expect(await response.json()).toMatchObject({ status: 'accepted' })
}

test('trả lời email: hiện "Đã gửi" và thư thật sự nằm trong Mailpit', async ({ page, request }) => {
  const customer = newCustomer('email')
  await sendEmail(request, customer, 'Hỏi về đơn hàng', 'Cho mình hỏi đơn hàng của mình với.')
  const id = await findTicketId(request, customer)

  await page.goto(`/tickets/${id}`)
  const answer = `Shop đã gửi hàng rồi ạ (${customer.name})`
  await reply(page, answer)
  await expect(conversation(page).getByText('Đã gửi', { exact: true })).toBeVisible()

  let mailId = ''
  await expect
    .poll(async () => {
      const response = await request.get(`${MAILPIT_URL}/api/v1/search`, { params: { query: `to:${customer.email}` } })
      const { messages } = await response.json()
      mailId = messages[0]?.ID ?? ''
      return messages.length
    })
    .toBe(1)
  const mail = await (await request.get(`${MAILPIT_URL}/api/v1/message/${mailId}`)).json()
  expect(mail.Text).toContain(answer)
})

// The request is cut at two points: before it leaves the browser, and after the server has stored the reply.
for (const { title, reachesServer } of [
  { title: 'gửi lỗi vì mất mạng thì giữ chữ, gửi lại chỉ lưu một tin', reachesServer: false },
  { title: 'máy chủ đã lưu nhưng mất phản hồi thì gửi lại vẫn chỉ có một tin', reachesServer: true },
]) {
  test(title, async ({ page, request }) => {
    const ticket = await createTicket(request, 'gửi lỗi')
    let failed = false
    await page.route(`**/api/tickets/${ticket.id}/messages`, async (route) => {
      if (route.request().method() !== 'POST' || failed) return route.fallback()
      failed = true
      if (reachesServer) expect((await route.fetch()).ok()).toBe(true)
      await route.abort()
    })

    await page.goto(`/tickets/${ticket.id}`)
    const answer = `Câu trả lời không được mất (${ticket.name})`
    await reply(page, answer)

    const error = page.getByRole('alert').filter({ hasText: 'Không kết nối được tới máy chủ.' })
    await expect(error).toBeVisible()
    await expect(replyBox(page)).toHaveValue(answer)

    await error.getByRole('button', { name: 'Thử lại' }).click()
    await expect(replyBox(page)).toHaveValue('')
    await expect(error).toHaveCount(0)

    const { messages } = await (await request.get(`/api/tickets/${ticket.id}/messages`)).json()
    expect(messages.filter((message: { body: string }) => message.body === answer)).toHaveLength(1)
  })
}

// CI has no Gemini key, so the /draft route is answered here. The assistant service itself, its
// drafts and what the server does with draftId are NOT covered by this test.
test('nháp AI: dùng, sửa, gửi kèm draftId', async ({ page, request }) => {
  const ticket = await createTicket(request, 'nháp')
  const body = 'Dạ, shop giao đến Huế trong 3 đến 4 ngày ạ.'
  let draft: object | null = {
    id: 4242,
    status: 'ready',
    body,
    reason: null,
    note: null,
    error: null,
    sources: [{ id: 'ship', title: 'Giao hàng', heading: 'Thời gian', body: 'Miền Trung: 3 đến 4 ngày.' }],
    createdAt: new Date().toISOString(),
  }
  await page.route(`**/api/tickets/${ticket.id}/draft`, (route) => route.fulfill({ json: { draft } }))

  await page.goto(`/tickets/${ticket.id}`)
  const card = page.getByRole('region', { name: 'Nháp của AI' })
  await expect(card).toContainText(body)
  await card.getByRole('button', { name: 'Dùng nháp' }).click()
  await expect(replyBox(page)).toHaveValue(body)

  const edited = `${body} Cảm ơn bạn!`
  await replyBox(page).fill(edited)
  const sent = page.waitForRequest((r) => r.method() === 'POST' && r.url().endsWith(`/api/tickets/${ticket.id}/messages`))
  // The real server drops a draft once it is answered.
  draft = null
  await page.getByRole('button', { name: 'Gửi trả lời' }).click()

  expect((await sent).postDataJSON()).toMatchObject({ body: edited, draftId: 4242 })
  await expect(conversation(page).getByText(edited)).toBeVisible()
  await expect(replyBox(page)).toHaveValue('')
})
