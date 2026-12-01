import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { afterEach, expect, it, vi } from 'vitest'
import StatusView from './StatusView.vue'

const okBody = {
  database: 'ok',
  migrations: 'current',
  seeded_users: 5000,
  llm_provider: 'mock',
  worker: { last_beat_at: '2026-12-01T10:58:00+03:00', age_seconds: 3, stale: false },
}

let mounted: VueWrapper | undefined

function jsonResponse(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

// Stubs fetch with one answer per call; the last answer repeats.
function stubFetch(...answers: Array<Response | Error | Promise<Response>>) {
  let call = 0
  const fetchMock = vi.fn(() => {
    const answer = answers[Math.min(call++, answers.length - 1)]
    return answer instanceof Error ? Promise.reject(answer) : Promise.resolve(answer)
  })
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

async function renderView() {
  mounted = mount(StatusView)
  await flushPromises()
  return mounted
}

// The page as the user reads it: every <dt> with its <dd>.
function readRows(wrapper: VueWrapper) {
  const terms = wrapper.findAll('dt').map((node) => node.text())
  const values = wrapper.findAll('dd').map((node) => node.text())
  return Object.fromEntries(terms.map((term, index) => [term, values[index]]))
}

afterEach(() => {
  mounted?.unmount()
  mounted = undefined
  vi.unstubAllGlobals()
})

// Covers: NFR-OPS-01
it('StatusView shows API and database status', async () => {
  // (a) 200: everything fine.
  stubFetch(jsonResponse(okBody))
  let wrapper = await renderView()
  expect(wrapper.get('h1').text()).toBe('Sistem durumu')
  expect(wrapper.get('h2').text()).toBe('Bağlantılar')
  expect(readRows(wrapper)).toEqual({
    API: 'erişilebilir',
    Veritabanı: 'bağlı',
    "Migration'lar": 'güncel',
    'Örnek veri': '5.000 kullanıcı',
    'Gönderim servisi': 'çalışıyor, son sinyal az önce',
    LLM: 'mock',
  })
  mounted?.unmount()

  // (b) 503 with the same body shape: the API answers, the database does not.
  stubFetch(
    jsonResponse(
      {
        database: 'unavailable',
        migrations: 'unknown',
        seeded_users: 0,
        llm_provider: 'mock',
        worker: null,
      },
      503,
    ),
  )
  wrapper = await renderView()
  expect(readRows(wrapper)).toEqual({
    API: 'erişilebilir',
    Veritabanı: 'erişilemiyor',
    "Migration'lar": 'bilinmiyor',
    'Örnek veri': 'bilinmiyor',
    'Gönderim servisi': 'bilinmiyor',
    LLM: 'mock',
  })
  mounted?.unmount()

  // (c) the request fails at the network level: the API is unreachable.
  stubFetch(new TypeError('Failed to fetch'))
  wrapper = await renderView()
  expect(readRows(wrapper)).toEqual({
    API: 'erişilemiyor',
    Veritabanı: 'erişilemiyor',
    "Migration'lar": 'bilinmiyor',
    'Örnek veri': 'bilinmiyor',
    'Gönderim servisi': 'bilinmiyor',
    LLM: 'bilinmiyor',
  })
})

// Covers: NFR-OPS-01
it('StatusView shows pending migrations and the anthropic provider', async () => {
  stubFetch(
    jsonResponse(
      {
        database: 'ok',
        migrations: 'pending',
        seeded_users: 0,
        llm_provider: 'anthropic',
        worker: null,
      },
      503,
    ),
  )

  const wrapper = await renderView()

  expect(readRows(wrapper)).toEqual({
    API: 'erişilebilir',
    Veritabanı: 'bağlı',
    "Migration'lar": 'bekleyen var',
    'Örnek veri': 'bilinmiyor',
    'Gönderim servisi': 'bilinmiyor',
    LLM: 'anthropic',
  })
})

// Covers: NFR-OPS-01
it('StatusView treats an HTML error page from the proxy as API unreachable', async () => {
  stubFetch(new Response('<html><body>502 Bad Gateway</body></html>', { status: 502 }))

  const wrapper = await renderView()

  expect(readRows(wrapper).API).toBe('erişilemiyor')
  expect(wrapper.text()).not.toContain('502')
})

// Covers: NFR-OPS-01
it('StatusView shows a loading message and aria-busy until the status arrives', async () => {
  let answer: (response: Response) => void = () => {}
  stubFetch(new Promise<Response>((resolve) => (answer = resolve)))

  mounted = mount(StatusView)
  await flushPromises()
  const region = mounted.get('[aria-live="polite"]')
  expect(region.attributes('aria-busy')).toBe('true')
  expect(region.text()).toBe('Kontrol ediliyor…')
  expect(mounted.find('dl').exists()).toBe(false)

  answer(jsonResponse(okBody))
  await flushPromises()

  // The same live region stays in place and now reports the result.
  expect(mounted.get('[aria-live="polite"]').element).toBe(region.element)
  expect(region.attributes('aria-busy')).toBe('false')
  expect(region.text()).toContain('erişilebilir')
})

// Covers: NFR-OPS-01
it('StatusView reloads the status when Yenile is pressed', async () => {
  const fetchMock = stubFetch(
    jsonResponse(okBody),
    jsonResponse(
      {
        database: 'unavailable',
        migrations: 'unknown',
        seeded_users: 0,
        llm_provider: 'mock',
        worker: null,
      },
      503,
    ),
  )
  const wrapper = await renderView()
  expect(readRows(wrapper).Veritabanı).toBe('bağlı')

  const button = wrapper.get('button')
  expect(button.text()).toBe('Yenile')
  expect(button.attributes('type')).toBe('button')
  await button.trigger('click')
  await flushPromises()

  expect(fetchMock).toHaveBeenCalledTimes(2)
  expect(readRows(wrapper).Veritabanı).toBe('erişilemiyor')
})

// Covers: NFR-OPS-01
it('StatusView ignores an older answer that arrives after a newer one', async () => {
  let answerOld: (response: Response) => void = () => {}
  const stale = new Promise<Response>((resolve) => (answerOld = resolve))
  stubFetch(
    stale,
    jsonResponse(
      {
        database: 'unavailable',
        migrations: 'pending',
        seeded_users: 0,
        llm_provider: 'mock',
        worker: null,
      },
      503,
    ),
  )

  mounted = mount(StatusView)
  await flushPromises()
  await mounted.get('button').trigger('click')
  await flushPromises()
  expect(readRows(mounted).Veritabanı).toBe('erişilemiyor')

  answerOld(jsonResponse(okBody))
  await flushPromises()

  expect(readRows(mounted).Veritabanı).toBe('erişilemiyor')
  expect(readRows(mounted)["Migration'lar"]).toBe('bekleyen var')
})

// Covers: FR-OBS-01
// Whether the send loop runs, and when it last signalled (A-23): fresh, stale, never.
it('StatusView shows when the worker last signalled', async () => {
  const withWorker = (worker: unknown) => jsonResponse({ ...okBody, worker })
  stubFetch(
    withWorker({ last_beat_at: '2026-12-01T10:58:00+03:00', age_seconds: 4, stale: false }),
    withWorker({ last_beat_at: '2026-12-01T10:57:00+03:00', age_seconds: 75, stale: true }),
    withWorker({ last_beat_at: null, age_seconds: null, stale: true }),
  )
  const wrapper = await renderView()
  const row = () => wrapper.findAll('.status-row').find((r) => r.text().startsWith('Gönderim'))
  expect(readRows(wrapper)['Gönderim servisi']).toBe('çalışıyor, son sinyal az önce')
  expect(row()?.find('.ui-status--success').exists()).toBe(true)

  await wrapper.get('button').trigger('click')
  await flushPromises()
  expect(readRows(wrapper)['Gönderim servisi']).toBe('yanıt vermiyor, son sinyal 1 dk 15 sn önce')
  expect(row()?.find('.ui-status--warning').exists()).toBe(true)

  await wrapper.get('button').trigger('click')
  await flushPromises()
  expect(readRows(wrapper)['Gönderim servisi']).toBe('hiç çalışmadı')
})
