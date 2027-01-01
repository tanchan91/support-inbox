import { defineConfig } from '@playwright/test'

// CI downloads Chromium; on a developer machine the installed Edge is used, so nothing is downloaded.
const channel = process.env.E2E_BROWSER_CHANNEL ?? (process.env.CI ? undefined : 'msedge')

export const STORAGE_STATE = 'e2e/.auth/agent.json'

export default defineConfig({
  testDir: './e2e',
  fullyParallel: true,
  workers: process.env.CI ? 2 : 4,
  forbidOnly: !!process.env.CI,
  // No retries: a test that only passes the second time should be seen.
  retries: 0,
  // A message crosses a queue and a worker before it shows up; this leaves room on a busy machine
  // and stays well below the 60 s polling interval, so real-time updates are still what is tested.
  expect: { timeout: 15_000 },
  timeout: 60_000,
  reporter: process.env.CI ? [['github'], ['html', { open: 'never' }]] : 'list',
  use: {
    baseURL: process.env.BASE_URL ?? 'http://localhost:3000',
    channel,
    locale: 'vi-VN',
    trace: 'retain-on-failure',
  },
  projects: [
    { name: 'setup', testMatch: 'auth.setup.ts' },
    { name: 'e2e', testMatch: '*.spec.ts', dependencies: ['setup'], use: { storageState: STORAGE_STATE } },
  ],
})
