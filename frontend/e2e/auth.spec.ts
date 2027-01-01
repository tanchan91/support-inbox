import { expect, test } from '@playwright/test'
import { randomUUID } from 'node:crypto'
import { createTicket, signIn } from './helpers'

// These start signed out.
const signedOut = { cookies: [], origins: [] }

test('mật khẩu sai thì báo lỗi và vẫn ở trang đăng nhập', async ({ browser }) => {
  const context = await browser.newContext({ storageState: signedOut })
  const page = await context.newPage()
  await page.goto('/login')

  // The limit counts wrong attempts per address and email, so each run uses its own email.
  await page.getByLabel('Email').fill(`sai.${randomUUID()}@example.com`)
  await page.getByLabel('Mật khẩu', { exact: true }).fill('mat-khau-sai')
  await page.getByRole('button', { name: 'Đăng nhập' }).click()

  await expect(page.getByRole('alert')).toHaveText('Email hoặc mật khẩu không đúng')
  await expect(page).toHaveURL(/\/login$/)
  await context.close()
})

test('trang cần đăng nhập chuyển tới đăng nhập rồi quay lại đúng chỗ', async ({ browser, request }) => {
  const ticket = await createTicket(request, 'đăng nhập')
  const context = await browser.newContext({ storageState: signedOut })
  const page = await context.newPage()

  await page.goto(`/tickets/${ticket.id}?box=all`)
  await expect(page).toHaveURL(/\/login$/)
  await signIn(page)

  await expect(page).toHaveURL(new RegExp(`/tickets/${ticket.id}\\?box=all$`))
  await expect(page.getByRole('heading', { name: ticket.subject })).toBeVisible()
  await context.close()
})
