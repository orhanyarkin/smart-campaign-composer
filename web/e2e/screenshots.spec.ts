import { expect, test, type Page } from '@playwright/test'
import completed from './fixtures/dashboard-completed.json' with { type: 'json' }

// The README images (A-33, NFR-OPS-04): the marketer's screens of the sample brief on
// the running stack, compared with the baselines in e2e/screenshots/, light theme only
// (playwright.config.ts). `make screenshots` refreshes the baselines; CI fails when one
// is stale.
//
// The screens come from the real stack, but two things in the API's answers differ on
// every run: the times (when the audience was counted, when the campaign was approved)
// and the campaign's short-link code. They are set to fixed values on their way to the
// page, so every image is whole, with nothing masked or hidden. The dashboard's numbers
// (the 429s, the throughput, the outcome of the mock's random failures) also differ on
// every run, so its event stream is served from a completed state recorded from a real
// run of the default stack, and the README says so (the user's decision 3A).

const SAMPLE_BRIEF =
  "Son 30 günde sepetine ürün ekleyip alışveriş yapmayan İstanbul'daki kullanıcılara %30 indirim hatırlatması gönder. Samimi ama kısa olsun."

const FIXED_TIME = '2026-12-01T14:07:00+03:00'
const TIME = /\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})/g
const FIXED_CODE = 'Ab3dE9xQ'
const CODE = /(\/r\/|\/c\/|utm_campaign=)[0-9A-Za-z]{8}/g

/** Sets the times and the short-link code of the API's JSON answers to fixed values. */
async function fixTimesAndCodes(page: Page) {
  await page.route('**/api/**', async (route) => {
    const url = route.request().url()
    // The streams go through untouched, as they arrive.
    if (url.endsWith('/content/generate') || url.endsWith('/events')) {
      return route.fallback()
    }
    const response = await route.fetch()
    if (!(response.headers()['content-type'] ?? '').includes('application/json')) {
      return route.fulfill({ response })
    }
    const body = (await response.text())
      .replace(TIME, FIXED_TIME)
      .replace(CODE, (_, prefix: string) => `${prefix}${FIXED_CODE}`)
    return route.fulfill({ response, body })
  })
}

// Covers: NFR-OPS-04
test("marketer's screens match the README images", async ({ page }) => {
  // The approval starts a real send of 532 messages; the image of its dashboard is the
  // recorded one, and the test waits for the real send to end at its close.
  test.setTimeout(120_000)
  await page.setViewportSize({ width: 1280, height: 960 })
  await fixTimesAndCodes(page)

  await page.goto('/')
  await page.getByLabel("Kampanya brief'i").fill(SAMPLE_BRIEF)
  await page.getByRole('button', { name: 'Kaydet ve kitleye geç' }).click()
  await page.getByRole('button', { name: 'Kitleyi çıkar' }).click()
  await expect(page.getByText('Onayda yeniden sayılır.', { exact: false })).toBeVisible()
  await expect(page).toHaveScreenshot('01-kitle.png')

  await page.getByRole('button', { name: 'Mesajlara geç' }).click()
  await page.getByRole('button', { name: 'Mesajları üret' }).click()
  await expect(page.getByText('Kontrolden geçti', { exact: true })).toBeVisible()
  await expect(page).toHaveScreenshot('02-mesajlar.png')

  await page.getByRole('button', { name: 'Onaya geç' }).click()
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Onay')
  await expect(page.getByRole('checkbox', { name: /^SMS/ })).toBeChecked()
  await expect(page).toHaveScreenshot('03-onay.png')

  await page.getByRole('button', { name: 'Onayla', exact: true }).click()
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Gönderim panosu')
  // The recorded completed state in place of the live stream, its times set to the same
  // fixed time as the approval's on this page, so the send does not end before it was
  // approved (the recorded run took 11 s, within that minute).
  await page.route('**/api/campaigns/*/events', (route) =>
    route.fulfill({
      status: 200,
      headers: { 'Content-Type': 'text/event-stream', 'Cache-Control': 'no-store' },
      body: `event: stats\ndata: ${JSON.stringify(completed).replace(TIME, FIXED_TIME)}\n\n`,
    }),
  )
  await page.reload()
  await expect(page.getByText('Tamamlandı', { exact: true })).toBeVisible()
  await expect(page).toHaveScreenshot('04-gonderim-panosu.png')

  // The real send this approval started ends before the next test, so no later test
  // waits behind it (the slice-reviewer's finding 7).
  const id = new URL(page.url()).pathname.split('/').pop()
  await expect
    .poll(
      async () =>
        (
          (await (await page.request.get(`/api/campaigns/${id}/stats`)).json()) as {
            status: string
          }
        ).status,
      { timeout: 90_000, intervals: [1000] },
    )
    .toBe('completed')
})
