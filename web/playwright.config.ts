import { defineConfig, devices } from '@playwright/test'

// The e2e tests run in the pinned Playwright image against the running compose stack
// (`make e2e`). Inside the compose network the UI is
// http://web.internal:8080 (the reason for the name is in compose.yaml).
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
  // The README images (A-33): one file per name, rewritten whole by `make screenshots`.
  snapshotPathTemplate: '{testDir}/screenshots/{arg}{ext}',
  // The images are compared in CI only, on linux/amd64 like the baselines. The pinned
  // image runs as arm64 on an Apple Silicon machine, where fonts can render a few pixels
  // apart, so `make e2e` there would fail for no reason: elsewhere the screens are driven
  // but not compared (the user's decision, 09-dashboard). `make screenshots` sets
  // UPDATE_SCREENSHOTS to write them.
  ignoreSnapshots: process.env.CI !== 'true' && process.env.UPDATE_SCREENSHOTS !== '1',
  expect: {
    toHaveScreenshot: {
      // A small tolerance for a stray anti-aliased pixel. A small change of text can
      // stay under it, so a change to a screen rewrites the baselines on purpose
      // (`make screenshots`), and does not rely on the comparison to catch it.
      maxDiffPixelRatio: 0.001,
    },
  },
  use: {
    baseURL: process.env.E2E_BASE_URL ?? 'http://web.internal:8080',
    // README screenshots use the light theme only (A-33).
    colorScheme: 'light',
    locale: 'tr-TR',
    trace: 'retain-on-failure',
  },
  projects: [{ name: 'chromium', use: { ...devices['Desktop Chrome'] } }],
})
