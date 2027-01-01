import { expect, type APIRequestContext, type Page } from '@playwright/test'
import { randomUUID } from 'node:crypto'

// The defaults of compose.yaml, for a local stack only.
export const AGENT_EMAIL = process.env.SEED_AGENT_EMAIL ?? 'agent@example.com'
export const AGENT_PASSWORD = process.env.SEED_AGENT_PASSWORD ?? 'local-agent-password'
export const INBOUND_TOKEN = process.env.INBOUND_TOKEN ?? 'local-inbound-token'

export type Customer = { name: string; email: string }

// A new customer on every run, so tests never see each other's tickets.
export function newCustomer(label: string): Customer {
  const id = randomUUID().slice(0, 8)
  return { name: `E2E ${label} ${id}`, email: `e2e.${id}@example.com` }
}

export async function signIn(page: Page) {
  await page.getByLabel('Email').fill(AGENT_EMAIL)
  await page.getByLabel('Mật khẩu', { exact: true }).fill(AGENT_PASSWORD)
  await page.getByRole('button', { name: 'Đăng nhập' }).click()
  await expect(page.getByRole('region', { name: 'Danh sách ticket' })).toBeVisible()
}

// The id of the customer's ticket, once the worker has stored it.
export async function findTicketId(request: APIRequestContext, customer: Customer): Promise<number> {
  let id = 0
  await expect
    .poll(async () => {
      const response = await request.get('/api/tickets', { params: { q: customer.name } })
      id = (await response.json()).tickets?.[0]?.id ?? 0
      return id
    })
    .toBeGreaterThan(0)
  return id
}

// A message from an external channel, through the same webhook such a channel would call.
export async function createTicket(request: APIRequestContext, label: string, body = 'Chào shop, đơn của mình đến đâu rồi?') {
  const customer = newCustomer(label)
  const subject = `Hỏi đơn hàng ${customer.name}`
  const response = await request.post('/api/inbound/messages', {
    headers: { 'X-Inbound-Token': INBOUND_TOKEN },
    data: {
      externalId: randomUUID(),
      channel: 'web',
      customerEmail: customer.email,
      customerName: customer.name,
      subject,
      body,
    },
  })
  expect(response.status()).toBe(202)
  return { ...customer, subject, body, id: await findTicketId(request, customer) }
}

export const conversation = (page: Page) => page.getByRole('log', { name: 'Tin nhắn' })
export const replyBox = (page: Page) => page.getByRole('textbox', { name: 'Nội dung trả lời' })
export const ticketLink = (page: Page, customer: Customer) =>
  page.getByRole('region', { name: 'Danh sách ticket' }).getByRole('link', { name: customer.name })

export async function reply(page: Page, text: string) {
  await replyBox(page).fill(text)
  await page.getByRole('button', { name: 'Gửi trả lời' }).click()
}

// The chat limits requests per address, so tests running together may have to press the button again.
export async function startChat(chat: Pick<Page, 'getByLabel' | 'getByRole'>, customer: Customer) {
  await chat.getByLabel('Tên của bạn').fill(customer.name)
  await chat.getByLabel('Email').fill(customer.email)
  await expect(async () => {
    const start = chat.getByRole('button', { name: 'Bắt đầu trò chuyện' })
    if (await start.isVisible()) await start.click()
    await expect(chat.getByRole('textbox', { name: 'Tin nhắn của bạn' })).toBeVisible({ timeout: 2000 })
  }).toPass({ timeout: 30_000 })
}

export async function sendChat(chat: Pick<Page, 'getByRole'>, text: string) {
  await chat.getByRole('textbox', { name: 'Tin nhắn của bạn' }).fill(text)
  await chat.getByRole('button', { name: 'Gửi', exact: true }).click()
  const retry = chat.getByRole('button', { name: 'Gửi lại' })
  await expect(async () => {
    if (await retry.isVisible()) await retry.click()
    await expect(chat.getByRole('log').getByText('Đang gửi…')).toHaveCount(0, { timeout: 2000 })
    await expect(retry).toHaveCount(0, { timeout: 100 })
  }).toPass({ timeout: 30_000 })
}

// Checks the page and every scrolling area, because the inbox scrolls inside its regions.
export async function expectNoSidewaysScroll(page: Page) {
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
