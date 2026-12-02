// Records the README demo (NFR-OPS-09, D-30): the CASE sample brief from the brief to
// the completed send, on the running stack and with the LLM it runs. Nothing is stubbed:
// the audience, the copy and the dashboard are the stack's own answers, and the send is
// a real one to the mock provider. It is not a test and not in CI: `make demo` runs it,
// then encode.ts makes the GIF.
//
// The frames are Playwright's screencast of the page, each with the time it was drawn.
// The cursor is Playwright's own action decoration, drawn over the page, not a part of
// the app. The moments the flow reaches each step are written next to the frames, so
// encode.ts can shorten the waits without a new recording.
import { chromium, type Locator, type Page } from '@playwright/test'
import { mkdirSync, rmSync, writeFileSync } from 'node:fs'
import { FRAMES_DIR, RECORDING, type MarkName, type Recording } from './recording.ts'

const BASE_URL = process.env.DEMO_BASE_URL ?? 'http://web:8080'
const VIEWPORT = { width: 1280, height: 800 }
const SAMPLE_BRIEF =
  "Son 30 günde sepetine ürün ekleyip alışveriş yapmayan İstanbul'daki kullanıcılara %30 indirim hatırlatması gönder. Samimi ama kısa olsun."
// The real Claude API can take a while and retry (D-03), and the queue may still hold
// another campaign's messages, so the flow waits for states, with long limits.
const LLM_LIMIT = 180_000
const SEND_LIMIT = 180_000

const status = (await (await fetch(`${BASE_URL}/api/status`)).json()) as {
  llm_provider?: string
}
const llmProvider = status.llm_provider ?? 'unknown'
console.log(`demo: recording on the stack's LLM: ${llmProvider}`)

// A take that fails leaves no recording, so `make demo-gif` cannot pair the old marks
// with the new frames.
rmSync(RECORDING, { force: true })
rmSync(FRAMES_DIR, { recursive: true, force: true })
mkdirSync(FRAMES_DIR, { recursive: true })

const frames: Recording['frames'] = []
const marks: Recording['marks'] = []
const mark = (name: MarkName) => marks.push({ name, t: Date.now() })

const browser = await chromium.launch()
try {
  const context = await browser.newContext({
    baseURL: BASE_URL,
    viewport: VIEWPORT,
    colorScheme: 'dark',
    locale: 'tr-TR',
    timezoneId: 'Europe/Istanbul',
  })
  const page = await context.newPage()
  await page.goto('/')
  await page.getByRole('heading', { level: 1, name: 'Yeni kampanya' }).waitFor()

  // The cursor only: the action titles would read like a test's log.
  await page.screencast.showActions({
    cursor: 'pointer',
    duration: 600,
    style: { title: 'display: none' },
  })
  await page.screencast.start({
    size: VIEWPORT,
    quality: 90,
    onFrame: ({ data, timestamp }) => {
      const file = `${String(frames.length).padStart(5, '0')}.jpg`
      writeFileSync(`${FRAMES_DIR}/${file}`, data)
      frames.push({ file, t: timestamp })
    },
  })
  try {
    await runFlow(page)
  } finally {
    await page.screencast.stop()
  }
} finally {
  await browser.close()
}

const recording: Recording = {
  recordedAt: new Date().toISOString(),
  llmProvider,
  viewport: VIEWPORT,
  frames,
  marks,
}
writeFileSync(RECORDING, JSON.stringify(recording, null, 1))
const seconds = (marks.at(-1)!.t - marks[0]!.t) / 1000
console.log(`demo: ${frames.length} frames over ${seconds.toFixed(1)} s`)

async function runFlow(page: Page) {
  const pause = (ms: number) => page.waitForTimeout(ms)
  // Scrolls smoothly until the target is in the middle of the screen, as a person would
  // before clicking it, instead of the jump a click makes by itself.
  const scrollTo = async (target: Locator) => {
    await target.evaluate((el) => el.scrollIntoView({ behavior: 'smooth', block: 'center' }))
    await pause(900)
  }

  mark('start')
  await pause(800)
  await page.getByLabel("Kampanya brief'i").pressSequentially(SAMPLE_BRIEF, { delay: 25 })
  await pause(700)
  await page.getByRole('button', { name: 'Kaydet ve kitleye geç' }).click()
  await page.waitForURL(/\/kampanya\/[0-9a-f-]{36}$/)
  await pause(900)

  await page.getByRole('button', { name: 'Kitleyi çıkar' }).click()
  mark('audience:wait')
  await page.getByText('Onayda yeniden sayılır.', { exact: false }).waitFor({ timeout: LLM_LIMIT })
  mark('audience:done')
  await pause(3000)

  await page.getByRole('button', { name: 'Mesajlara geç' }).click()
  await page.getByRole('heading', { level: 1, name: 'Mesajlar' }).waitFor()
  await pause(900)
  await page.getByRole('button', { name: 'Mesajları üret' }).click()
  mark('content:wait')
  await page.getByText('Kontrolden geçti', { exact: true }).waitFor({ timeout: LLM_LIMIT })
  mark('content:done')
  await pause(2000)
  const toApproval = page.getByRole('button', { name: 'Onaya geç' })
  await scrollTo(toApproval)
  await pause(1500)
  await toApproval.click()

  // The channels, counted again, are at the top of the approval step.
  await page.getByRole('heading', { level: 1, name: 'Onay' }).waitFor()
  await pause(2500)
  const approve = page.getByRole('button', { name: 'Onayla', exact: true })
  await scrollTo(approve)
  await pause(1200)
  await approve.click()
  mark('send:start')
  await page.getByRole('heading', { level: 1, name: 'Gönderim panosu' }).waitFor()
  await page.getByText('Tamamlandı', { exact: true }).waitFor({ timeout: SEND_LIMIT })
  mark('send:done')
  await pause(3500)
  mark('end')
}
