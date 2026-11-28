import { defineConfig, devices } from '@playwright/test'

// The e2e tests run in the pinned Playwright image against the running compose stack
// (`make e2e`). Inside the compose network the UI is http://web:8080.
export default defineConfig({
  testDir: './e2e',
  fullyParallel: false,
  forbidOnly: true,
  retries: 0,
  reporter: [['list']],
  timeout: 30_000,
  use: {
    baseURL: process.env.E2E_BASE_URL ?? 'http://web:8080',
    // README screenshots use the light theme only (A-33).
    colorScheme: 'light',
    locale: 'tr-TR',
    trace: 'retain-on-failure',
  },
  projects: [{ name: 'chromium', use: { ...devices['Desktop Chrome'] } }],
})
