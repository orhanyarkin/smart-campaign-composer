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

// The happy path, extended slice by slice (PLAN §2 item 5). Slice 2 ends at the validated
// copy; approval, sending and the completed dashboard follow in later slices.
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

  // Content (slice 2): the demo LLM streams the copy, the backend validates it.
  await page.getByRole('button', { name: 'Mesajlara geç' }).click()
  await expect(page.locator('[aria-current="step"]')).toContainText('İçerik')
  const reference = page.getByRole('complementary', { name: 'Brief ve kitle' })
  await expect(reference).toContainText(SAMPLE_SENTENCE)
  await expect(page.getByRole('button', { name: 'Onaya geç' })).toBeDisabled()
  await page.getByRole('button', { name: 'Mesajları üret' }).click()
  await expect(page.getByText('Doğrulanıyor')).toBeVisible()
  await expectSampleContent(page)
  await expect(page.getByText('1. denemede doğrulandı.')).toBeVisible()

  // A reload shows the stored copy again, without another LLM run.
  await page.reload()
  await expectSampleContent(page)
  await expect(page.getByText('Kayıtlı mesajlar.')).toBeVisible()
  await expect(reference).toContainText('SMS 246 kişi')
})

// The copy the demo LLM writes for the sample brief, validated: approval opens.
async function expectSampleContent(page: Page) {
  const sms = page.getByRole('region', { name: 'SMS', exact: true })
  await expect(sms).toContainText('%30 indirim')
  await expect(sms).toContainText('{{first_name}}')
  await expect(page.getByText('Doğrulandı', { exact: true })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Onaya geç' })).toBeEnabled()
}

// D-11: the brief stays in view beside the copy, so the marketer can check one against
// the other. The campaign is made through the API, and the page is scrolled to the end.
// Covers: FR-UI-01
test('brief stays in view beside the content', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 })
  const created = await page.request.post('/api/campaigns', {
    data: { brief: SAMPLE_BRIEF },
    headers: { 'Idempotency-Key': `layout-${crypto.randomUUID()}` },
  })
  const { id } = (await created.json()) as { id: string }
  expect((await page.request.post(`/api/campaigns/${id}/audience`)).ok()).toBe(true)
  expect(await (await page.request.post(`/api/campaigns/${id}/content/generate`)).text()).toContain(
    'event: validated',
  )

  await page.goto(`/kampanya/${id}`)
  await expect(page.getByText('Kayıtlı mesajlar.')).toBeVisible()
  await page.getByRole('button', { name: 'Onaya geç' }).scrollIntoViewIfNeeded()
  await page.mouse.wheel(0, 2000)
  const reference = page.getByRole('complementary', { name: 'Brief ve kitle' })
  await expect(reference.getByText('Son 30 günde sepetine')).toBeInViewport()
  // Beside, not above: the reference column starts left of the work column.
  const brief = await reference.boundingBox()
  const work = await page.getByRole('region', { name: 'Mesajlar' }).boundingBox()
  expect(brief && work && brief.x + brief.width <= work.x).toBe(true)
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

// The brief, audience and content steps with the keyboard alone (NFR-A11Y-01).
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

  await tabTo(page, page.getByRole('button', { name: 'Mesajlara geç' }))
  await page.keyboard.press('Enter')
  await tabTo(page, page.getByRole('button', { name: 'Mesajları üret' }))
  await page.keyboard.press('Enter')
  await expectSampleContent(page)
})
