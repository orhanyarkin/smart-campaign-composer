import { expect, test } from '@playwright/test'

// The walking skeleton end to end: the browser loads the app from nginx, the app calls
// /api/status through the nginx proxy, and the api answers from the database.
// Covers: NFR-OPS-01, DEL-01
test('status page reaches the database through nginx and the API', async ({ page }) => {
  await page.goto('/durum')
  await expect(page).toHaveTitle('Smart Campaign Composer')
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Sistem durumu')

  const status = page.getByRole('region', { name: 'Bağlantılar' })
  // One <div> per row of the description list: <dt>label</dt><dd>value</dd>.
  const value = (label: string) =>
    status.locator('dl > div', { has: page.getByText(label, { exact: true }) }).locator('dd')

  await expect(value('API')).toHaveText('erişilebilir')
  await expect(value('Veritabanı')).toHaveText('bağlı')
  await expect(value("Migration'lar")).toHaveText('güncel')
  await expect(value('LLM')).toHaveText('mock')

  // The refresh button works from the keyboard.
  await page.getByRole('button', { name: 'Yenile' }).focus()
  await page.keyboard.press('Enter')
  await expect(value('Veritabanı')).toHaveText('bağlı')
})

// The stack `docker compose up` started has run the seed job before the api, so the
// status page reports the 5,000 seeded users next to the mock LLM.
// Covers: NFR-OPS-01, DEL-01
test('status page shows the seeded users and the mock LLM', async ({ page }) => {
  await page.goto('/durum')
  const status = page.getByRole('region', { name: 'Bağlantılar' })
  const value = (label: string) =>
    status.locator('dl > div', { has: page.getByText(label, { exact: true }) }).locator('dd')

  await expect(value('Örnek veri')).toHaveText('5.000 kullanıcı')
  await expect(value('LLM')).toHaveText('mock')
})

// The worker of that stack writes its heartbeat, and the status page says it runs
// (FR-OBS-01, A-23).
// Covers: FR-OBS-01
test('status page shows that the send service runs', async ({ page }) => {
  await page.goto('/durum')
  const status = page.getByRole('region', { name: 'Bağlantılar' })
  const value = status
    .locator('dl > div', { has: page.getByText('Gönderim servisi', { exact: true }) })
    .locator('dd')
  await expect(value).toHaveText(/^çalışıyor, (az önce|\d+ sn önce) yanıt verdi$/)
})
