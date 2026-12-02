import { expect, test, type Locator, type Page } from '@playwright/test'

// The CASE sample brief. With the demo LLM (the default, no key) and the seed, it gives
// the §4.4 rule and the same counts on every run: the seed is deterministic and its
// event times are re-anchored on every start.
const SAMPLE_BRIEF =
  "Son 30 günde sepetine ürün ekleyip alışveriş yapmayan İstanbul'daki kullanıcılara %30 indirim hatırlatması gönder. Samimi ama kısa olsun."
const SAMPLE_SENTENCE =
  "İstanbul'daki, son 30 günde en az 1 kez sepetine ürün ekleyen ve son 30 günde alışveriş yapmayan kullanıcılar."

// GET /api/campaigns/{id}/stats, as far as these tests read it (FR-SND-09).
interface SendStats {
  status: string
  channels: {
    channel: 'sms' | 'email'
    frozen: number
    accepted: number
    failed: number
    failed_validation: number
    skipped_no_consent: number
    unknown: number
  }[]
}

const fmt = (n: number) => new Intl.NumberFormat('tr-TR').format(n)

/**
 * The number of one count of a channel in the dashboard's table: the row named label, the
 * column of the channel (column 0 is SMS, 1 e-mail, when both are approved).
 */
function figure(page: Page, column: number, label: string): Locator {
  return (
    page
      .getByRole('table', { name: 'Kanal başına gönderim sayıları' })
      .locator('tbody tr', {
        has: page.getByRole('rowheader', { name: label, exact: true }),
      })
      // Each column has a number cell and a unit cell.
      .locator('td.ui-count-number')
      .nth(column)
  )
}

async function expectSampleAudience(page: Page) {
  await expect(page.locator('.t-lead')).toHaveText(SAMPLE_SENTENCE)
  const figure = (name: string) => page.locator('.ui-figure', { hasText: name })
  await expect(figure('SMS')).toContainText('246')
  await expect(figure('E-posta')).toContainText('286')
  await expect(page.getByText('Onayda yeniden sayılır.', { exact: false })).toBeVisible()
  // The attempt is kept, in the closed details (ui-taste "Primary and secondary
  // information"); the keyboard test below must not need a click to get past it.
  const attempt = page.getByText('Kural 1. denemede kontrolden geçti.')
  await expect(attempt).toBeAttached()
  await expect(attempt).toBeHidden()
}

// The happy path, extended slice by slice (PLAN §2 item 5). Slice 5 ends at the completed
// send; the dashboard follows in slice 7.
// Covers: NFR-OPS-04
test('marketer runs sample brief to completed dashboard', async ({ page }) => {
  // The send of 532 messages with the mock's failures, delays and 429s takes about 10 s
  // on an empty queue (measured 2026-12-01). On a stack used before, the queue may still
  // hold other campaigns' messages, which go first, so the test allows more than the
  // default 30 s.
  test.setTimeout(120_000)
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
  await expect(page.locator('[aria-current="step"]')).toContainText('Mesajlar')
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Mesajlar')
  const reference = page.getByRole('complementary', { name: 'Brief ve kitle' })
  await expect(reference).toContainText(SAMPLE_SENTENCE)
  // Approval is not offered before the copy is checked.
  await expect(page.getByRole('button', { name: 'Onaya geç' })).toHaveCount(0)
  await page.getByRole('button', { name: 'Mesajları üret' }).click()
  await expect(page.getByText('Mesajlar yazılıyor', { exact: true })).toBeVisible()
  await expectSampleContent(page)
  await expect(page.getByText('1. denemede geçti ve kaydedildi.')).toBeVisible()

  // A reload shows the stored copy again, without another LLM run.
  await page.reload()
  await expectSampleContent(page)
  await expect(page.getByText('Kaydedildi.', { exact: true })).toBeVisible()
  await expect(reference).toContainText('SMS 246 kişi')

  // Review and edit (slice 4): the box becomes the edit field, the cost follows the
  // typing, and the backend checks the save again.
  const sms = page.getByRole('region', { name: 'SMS', exact: true })
  await page.getByRole('button', { name: 'Adı kayıtlı olmayana' }).click()
  // A recipient without a name gets the copy without the address, its next word a
  // capital (D-23).
  await expect(sms).not.toContainText('Şükriye')
  await expect(sms).toContainText('Sepetinde %30 indirim seni bekliyor. Hemen al:')
  await sms.getByRole('button', { name: 'Düzenle' }).click()
  const field = sms.getByLabel('Metin')
  await expect(field).toBeFocused()
  await field.fill('{{first_name}}, sepetin seni bekliyor: %30 indirim! {{campaign_url}}')
  await expect(page.getByTestId('sms-cost')).toContainText('En uzun isimle 1 SMS olarak gidecek.')
  await page.getByRole('button', { name: 'Kaydet', exact: true }).click()
  await expect(page.getByText('Yapay zekâ ile hazırlandı, elle düzenlendi')).toBeVisible()
  await expect(sms.getByTestId('sms-parts')).toHaveText('En uzun isimle 1 SMS olarak gidecek.')

  // Approval (slice 4): the channels with their counts made again, the messages that go
  // out, and the approval, which freezes the audience.
  await page.getByRole('button', { name: 'Onaya geç' }).click()
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Onay')
  await expect(page.getByRole('checkbox', { name: /^SMS/ })).toBeChecked()
  await expect(page.getByRole('checkbox', { name: /^E-posta/ })).toBeChecked()
  await expect(sms).toContainText('sepetin seni bekliyor: %30 indirim!')
  // What the approval does is said beside the button, with the numbers.
  // ... and the SMS it sends at most (FR-CNT-10): this copy is one SMS for everyone.
  await expect(
    page.getByText(
      'Onaylarsanız 246 kişiye SMS (en uzun isimle kişi başı 1, yaklaşık 246 SMS) ve 286 kişiye birer e-posta',
      {
        exact: false,
      },
    ),
  ).toBeVisible()
  await page.getByRole('button', { name: 'Onayla', exact: true }).click()
  // The approval is done; the send's dashboard is the step now (FR-OBS-01).
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Gönderim panosu')
  await expect(page.getByText('Onaylandı', { exact: true })).toBeVisible()
  // "Onayla" was at the bottom of the page: the new step shows from its top, its title
  // focused, so what says it worked is in view (ui-taste): the dashboard's first lines,
  // the send queued or going; the approval record sits below the dashboard.
  await expect(page.getByRole('heading', { level: 1 })).toBeFocused()
  await expect(page.locator('.send-board-status')).toBeInViewport()
  // The SMS now carries the campaign's own short link.
  await expect(sms).toContainText(/\/r\/[0-9A-Za-z]{8}/)

  // Send (slice 5): the worker sends to the mock provider, which fails, answers late and
  // says 429 now and then; the dashboard follows the send's event stream through nginx
  // until every message has ended (slice 7), and says how many SMS went out, each
  // counted as it was sent.
  await expect(page.getByText('Gönderiliyor', { exact: true })).toBeVisible({ timeout: 90_000 })
  await expect(page.getByText('Tamamlandı', { exact: true })).toBeVisible({ timeout: 90_000 })
  // The result is announced to screen readers too, within 5 s (NFR-A11Y-01). Waiting for
  // it first means the hidden live region always holds the same sentences as the visible
  // lines below, whatever the timing (in CI it sometimes did, locally it had not yet).
  await expect(page.locator('.visually-hidden[aria-live="polite"]')).toContainText(
    'SMS: onaylanan 246 kişi',
    { timeout: 6_000 },
  )
  // Per channel, one line: the approved people, how many got it (with the SMS that went
  // out) and how many did not. Looked for in the visible state block, not the live region.
  const state = page.locator('.send-board-state')
  await expect(state.getByText(/^SMS: onaylanan 246 kişi.* gönderil(di|medi).*\.$/)).toBeVisible()
  await expect(
    state.getByText(/^E-posta: onaylanan 286 kişi.* gönderil(di|medi).*\.$/),
  ).toBeVisible()
  // Every message ended: the ones that went out and the ones that did not add up to the
  // frozen audience (FR-SND-09).
  const id = new URL(page.url()).pathname.split('/').pop()
  const stats = (await (await page.request.get(`/api/campaigns/${id}/stats`)).json()) as SendStats
  expect(stats.status).toBe('completed')
  for (const c of stats.channels) {
    expect(c.accepted + c.failed + c.failed_validation + c.skipped_no_consent + c.unknown).toBe(
      c.frozen,
    )
    // The dashboard's counts per channel are the send's (FR-OBS-01).
    const col = c.channel === 'sms' ? 0 : 1
    await expect(figure(page, col, 'Onaylanan')).toHaveText(fmt(c.frozen))
    await expect(figure(page, col, 'Gönderildi')).toHaveText(fmt(c.accepted))
    await expect(figure(page, col, 'Gönderilecek')).toHaveText('0')
    await expect(figure(page, col, 'Gönderilmedi')).toHaveText(
      fmt(c.failed + c.failed_validation + c.skipped_no_consent),
    )
    await expect(figure(page, col, 'Sonucu bilinmiyor')).toHaveText(fmt(c.unknown))
  }

  // After a reload the send is what the page opens on, and nothing can be edited.
  await page.reload()
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Gönderim panosu')
  await expect(page.getByText('Tamamlandı', { exact: true })).toBeVisible()
  await expect(page.getByText('Onaylandı', { exact: true })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Düzenle' })).toHaveCount(0)
  // The counts are in one place: the reference column keeps only the rule.
  await expect(reference).toContainText(SAMPLE_SENTENCE)
  await expect(reference).not.toContainText('kişi')
})

// The copy the demo LLM writes for the sample brief, validated: approval opens. The SMS
// shows as the seed's longest name gets it: the benefit right after the name, an action
// before the link, and only the brief's facts (FR-CNT-18). The app sends the one-part
// prompt, so it goes out as one message even with that name.
async function expectSampleContent(page: Page) {
  const sms = page.getByRole('region', { name: 'SMS', exact: true })
  await expect(sms).toContainText(
    'Şükriye Gülçiçek Ayşegül Özlem, sepetinde %30 indirim seni bekliyor. Hemen al:',
  )
  await expect(sms).not.toContainText('{{')
  await expect(sms.getByTestId('sms-parts')).toHaveText('En uzun isimle 1 SMS olarak gidecek.')
  await expect(page.getByText('Kontrolden geçti', { exact: true })).toBeVisible()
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
  await expect(page.getByText('Kaydedildi.', { exact: true })).toBeVisible()
  await page.getByRole('button', { name: 'Onaya geç' }).scrollIntoViewIfNeeded()
  await page.mouse.wheel(0, 2000)
  const reference = page.getByRole('complementary', { name: 'Brief ve kitle' })
  await expect(reference.getByText('Son 30 günde sepetine')).toBeInViewport()
  // Beside, not above: the reference column starts left of the work column.
  const brief = await reference.boundingBox()
  const work = await page.getByRole('region', { name: 'SMS', exact: true }).boundingBox()
  expect(brief && work && brief.x + brief.width <= work.x).toBe(true)
})

// Presses Tab until target has the focus, so the test follows the real tab order.
async function tabTo(page: Page, target: Locator) {
  for (let i = 0; i < 40; i++) {
    try {
      await expect(target).toBeFocused({ timeout: 100 })
      return
    } catch {
      await page.keyboard.press('Tab')
    }
  }
  throw new Error('the control was not reachable with Tab')
}

// Every step with the keyboard alone, from the brief to the completed dashboard and its
// next action (NFR-A11Y-01).
// Covers: NFR-A11Y-01
test('marketer completes sample brief with keyboard only', async ({ page }) => {
  // The send of 532 messages, as in the happy path above.
  test.setTimeout(120_000)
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

  // Approval and the send: the dashboard follows to the end, and its next action is
  // reached with Tab too.
  await tabTo(page, page.getByRole('button', { name: 'Onaya geç' }))
  await page.keyboard.press('Enter')
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Onay')
  await tabTo(page, page.getByRole('button', { name: 'Onayla', exact: true }))
  await page.keyboard.press('Enter')
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Gönderim panosu')
  await expect(page.getByText('Tamamlandı', { exact: true })).toBeVisible({ timeout: 90_000 })
  await tabTo(page, page.getByRole('link', { name: 'Yeni kampanya başlat' }))
  await page.keyboard.press('Enter')
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Yeni kampanya')
})

// A send at a later time (B-1, D-29), through the running stack: the approval takes the
// suggested time, the dashboard says when the send starts, the marketer cancels it after
// the question, and no message of it is ever sent. The time itself is days away, so
// the send at the time is proven by the Go tests on a clock they move.
// Covers: B-1
test('a scheduled campaign shows its start time and can be cancelled', async ({ page }) => {
  await page.goto('/')
  await page.getByLabel("Kampanya brief'i").fill(SAMPLE_BRIEF)
  await page.getByRole('button', { name: 'Kaydet ve kitleye geç' }).click()
  await expect(page).toHaveURL(/\/kampanya\/[0-9a-f-]{36}$/)
  await page.getByRole('button', { name: 'Kitleyi çıkar' }).click()
  await expectSampleAudience(page)
  await page.getByRole('button', { name: 'Mesajlara geç' }).click()
  await page.getByRole('button', { name: 'Mesajları üret' }).click()
  await expectSampleContent(page)
  await page.getByRole('button', { name: 'Onaya geç' }).click()
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Onay')

  // "Hemen" is the default; a later time is a date and time in Türkiye time.
  await expect(page.getByRole('button', { name: 'Hemen' })).toHaveAttribute('aria-pressed', 'true')
  await page.getByRole('button', { name: 'İleri bir tarihte' }).click()
  const when = page.getByLabel('Gönderim zamanı')
  const picked = await when.inputValue()
  expect(picked).toMatch(/^\d{4}-\d{2}-\d{2}T10:00$/)
  await expect(
    page.getByText('Türkiye saati. En erken 5 dakika, en geç 7 gün sonrası.'),
  ).toBeVisible()
  await expect(
    page.getByText(/itibarıyla başlar \(Türkiye saati\)\. Kitle şimdi, onay anında belirlenir/),
  ).toBeVisible()
  await page.getByRole('button', { name: 'Onayla', exact: true }).click()

  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Gönderim panosu')
  const status = page.locator('.send-board-status')
  await expect(status).toContainText('Zamanlandı')
  await expect(status).toContainText(/(gün|saat).* sonra/)
  await expect(
    page.getByText(
      /gönderilmek üzere onaylandı; gönderim .* 10:00 itibarıyla başlayacak \(Türkiye saati\)\./,
    ),
  ).toBeVisible()
  const id = new URL(page.url()).pathname.split('/').pop()
  const before = (await (await page.request.get(`/api/campaigns/${id}/stats`)).json()) as {
    status: string
    send_at: string
  }
  expect(before.status).toBe('approved')
  expect(before.send_at.slice(0, 16)).toBe(picked)

  // The cancel asks first, then cancels; the stream brings the cancelled state.
  await page.getByRole('button', { name: 'Gönderimi iptal et' }).click()
  await expect(page.getByText('Gönderim iptal edilsin mi?')).toBeVisible()
  await page.getByRole('button', { name: 'Gönderimi iptal et' }).click()
  await expect(status).toContainText('İptal edildi')
  await expect(
    page.getByText('Gönderim başlamadan iptal edildi; hiçbir mesaj gönderilmedi.'),
  ).toBeVisible()
  await expect(page.getByRole('button', { name: 'Gönderimi iptal et' })).toHaveCount(0)

  // Every delivery is cancelled and none was tried; a reload opens on the same state.
  const after = (await (
    await page.request.get(`/api/campaigns/${id}/stats`)
  ).json()) as SendStats & {
    channels: { cancelled: number; sending: number }[]
  }
  expect(after.status).toBe('cancelled')
  for (const c of after.channels) {
    expect(c.cancelled).toBe(c.frozen)
    expect(c.accepted + c.failed + c.unknown + c.sending).toBe(0)
  }
  await page.reload()
  await expect(status).toContainText('İptal edildi')
  await expect(page.getByRole('link', { name: 'Yeni kampanya başlat' })).toBeVisible()
})
