import { test as setup } from '@playwright/test'
import { STORAGE_STATE } from '../playwright.config'
import { signIn } from './helpers'

// One sign-in shared by all tests, so that they stay clear of the login limit.
setup('đăng nhập một lần cho cả bộ test', async ({ page }) => {
  await page.goto('/login')
  await signIn(page)
  await page.context().storageState({ path: STORAGE_STATE })
})
