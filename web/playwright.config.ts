import { defineConfig, devices } from '@playwright/test'

// The e2e tests run in the pinned Playwright image against the running compose stack
// (`make e2e`). Inside the compose network the UI is http://web:8080.
export default defineConfig({
  testDir: './e2e',
  fullyParallel: false,
  // One at a time: several tests approve a send, and sends running side by side would
  // queue behind each other, so each test's wait would depend on the others.
  workers: 1,
  forbidOnly: true,
  retries: 0,
  reporter: [['list']],
  timeout: 30_000,
  // The README images (A-33): one file per name, refreshed by `make screenshots`.
  snapshotPathTemplate: '{testDir}/screenshots/{arg}{ext}',
  expect: {
    toHaveScreenshot: {
      // Rendering in the one pinned image is the same from run to run; this absorbs a
      // stray anti-aliased pixel, never a change a reader would see.
      maxDiffPixelRatio: 0.001,
    },
  },
  use: {
    baseURL: process.env.E2E_BASE_URL ?? 'http://web:8080',
    // README screenshots use the light theme only (A-33).
    colorScheme: 'light',
    locale: 'tr-TR',
    trace: 'retain-on-failure',
  },
  projects: [{ name: 'chromium', use: { ...devices['Desktop Chrome'] } }],
})
