import { expect, test, type Locator, type Page } from '@playwright/test'

// The CASE sample brief. With the demo LLM (the default, no key) and the seed, it gives
// the §4.4 rule and the same counts on every run: the seed is deterministic and its
// event times are re-anchored on every start.
const SAMPLE_BRIEF =
  "Son 30 günde sepetine ürün ekleyip alışveriş yapmayan İstanbul'daki kullanıcılara %30 indirim hatırlatması gönder. Samimi ama kısa olsun."
const SAMPLE_SENTENCE =
  "İstanbul'daki, son 30 günde en az 1 kez sepetine ürün ekleyen ve son 30 günde alışveriş yapmayan kullanıcılar."

async function expectSampleAudience(page: Page) {
  await expect(page.locator('.t-lead')).toHaveText(SAMPLE_SENTENCE)
  const figure = (name: string) => page.locator('.ui-figure', { hasText: name })
  await expect(figure('SMS')).toContainText('246')
  await expect(figure('E-posta')).toContainText('286')
  await expect(page.getByText('1. denemede doğrulandı.')).toBeVisible()
  await expect(page.getByText('Onayda yeniden sayılır.', { exact: false })).toBeVisible()
}

// The happy path, extended slice by slice (PLAN §2 item 5). Slice 1 ends at the audience
// counts; content, approval, sending and the completed dashboard follow in later slices.
// Covers: NFR-OPS-04
test('marketer runs sample brief to completed dashboard', async ({ page }) => {
  await page.goto('/')
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Yeni kampanya')
  await expect(page.getByRole('navigation', { name: 'Kampanya adımları' })).toContainText('Brief')

  await page.getByLabel("Kampanya brief'i").fill(SAMPLE_BRIEF)
  await page.getByRole('button', { name: 'Kaydet ve kitleye geç' }).click()
  await expect(page).toHaveURL(/\/kampanya\/[0-9a-f-]{36}$/)
  await expect(page.getByRole('region', { name: 'Brief' })).toContainText('Son 30 günde sepetine')

  await page.getByRole('button', { name: 'Kitleyi çıkar' }).click()
  await expectSampleAudience(page)
  // A reload shows the stored rule again, counted anew, without another LLM run.
  await page.reload()
  await expect(page.locator('.t-lead')).toHaveText(SAMPLE_SENTENCE)
  await expect(page.locator('.ui-figure', { hasText: 'SMS' })).toContainText('246')
  await expect(page.getByText('Kayıtlı kural, şimdi yeniden sayıldı.')).toBeVisible()
  // The audience step is done; content is the current step now.
  await expect(page.locator('[aria-current="step"]')).toContainText('İçerik')
})

// Presses Tab until target has the focus, so the test follows the real tab order.
async function tabTo(page: Page, target: Locator) {
  for (let i = 0; i < 20; i++) {
    try {
      await expect(target).toBeFocused({ timeout: 100 })
      return
    } catch {
      await page.keyboard.press('Tab')
    }
  }
  throw new Error('the control was not reachable with Tab')
}

// The brief and the audience steps with the keyboard alone (NFR-A11Y-01, slice 1).
// Covers: NFR-A11Y-01
test('marketer completes sample brief with keyboard only', async ({ page }) => {
  await page.goto('/')
  await tabTo(page, page.getByLabel("Kampanya brief'i"))
  await page.keyboard.type(SAMPLE_BRIEF)
  await tabTo(page, page.getByRole('button', { name: 'Kaydet ve kitleye geç' }))
  await page.keyboard.press('Enter')
  await expect(page).toHaveURL(/\/kampanya\/[0-9a-f-]{36}$/)

  await tabTo(page, page.getByRole('button', { name: 'Kitleyi çıkar' }))
  await page.keyboard.press('Enter')
  await expectSampleAudience(page)
})
