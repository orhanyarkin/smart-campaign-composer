import { expect, test } from '@playwright/test'

// The walking skeleton end to end: the browser loads the app from nginx, the app calls
// /api/status through the nginx proxy, and the api answers from the database.
// Covers: NFR-OPS-01, DEL-01
test('status page reaches the database through nginx and the API', async ({ page }) => {
  await page.goto('/')
  await expect(page).toHaveTitle('Smart Campaign Composer')
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Smart Campaign Composer')

  const status = page.getByRole('region', { name: 'Sistem durumu' })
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
