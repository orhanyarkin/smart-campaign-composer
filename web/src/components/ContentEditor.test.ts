import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { afterEach, expect, it, vi } from 'vitest'
import type { RenderContext } from '../api/campaigns'
import vectors from '../testdata/limits_vectors.json'
import ContentEditor from './ContentEditor.vue'
import ContentPreview from './ContentPreview.vue'

let mounted: VueWrapper | undefined

const renderContext: RenderContext = {
  longest_name: 'Muhammed Emin',
  fallback: 'Değerli müşterimiz',
  sms_link: 'http://localhost:8080/r/xxxxxxxx',
  email_link:
    'https://shop.example.com/c/xxxxxxxx?utm_source=scc&utm_medium=email&utm_campaign=xxxxxxxx',
  sms_footer: '\nRET:ORNEK->0000 MERSIS:0000000000000000',
  email_footer:
    '\n\nÖrnek Gönderici (örnek veri) · MERSİS 0000000000000000\nE-posta listemizden çıkmak için: http://localhost:8080/api/unsubscribe/xxxxxxxxxxxxxxxxxxxxxx',
}

const copy = {
  sms: { body: '{{first_name}}, sepetin seni bekliyor: %30 indirim! {{campaign_url}}' },
  email: {
    subject: '{{first_name}}, %30 indirim seni bekliyor',
    body: 'Merhaba {{first_name}},\n\nSon gün 5 Aralık.',
  },
}

/** A server-sent event stream the test writes into. */
function sse() {
  let ctrl!: ReadableStreamDefaultController<Uint8Array>
  const body = new ReadableStream<Uint8Array>({
    start(c) {
      ctrl = c
    },
  })
  const enc = new TextEncoder()
  return {
    body,
    send(name: string, data: unknown) {
      ctrl.enqueue(enc.encode(`event: ${name}\ndata: ${JSON.stringify(data)}\n\n`))
    },
    raw(text: string) {
      ctrl.enqueue(enc.encode(text))
    },
    close() {
      ctrl.close()
    },
    error(reason: unknown) {
      ctrl.error(reason)
    },
  }
}

type Stream = ReturnType<typeof sse>

/** Stubs fetch with the stream; an abort errors the body, as a closed connection does. */
function serve(stream: Stream) {
  const fetchMock = vi.fn((_url: string, init?: RequestInit) => {
    init?.signal?.addEventListener('abort', () => stream.error(init.signal?.reason))
    return Promise.resolve(
      new Response(stream.body, { status: 200, headers: { 'Content-Type': 'text/event-stream' } }),
    )
  })
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

function attempt(n: number) {
  return { n, of: 3, stage_seconds: 180, render_context: renderContext }
}

function render() {
  mounted = mount(ContentEditor, { props: { campaignId: 'c1', stageSeconds: 180 } })
  return mounted
}

function button(wrapper: VueWrapper, text: string) {
  const found = wrapper.findAll('button').find((b) => b.text() === text)
  if (!found) {
    throw new Error(`no button "${text}" in: ${wrapper.text()}`)
  }
  return found
}

function liveRegion(wrapper: VueWrapper) {
  return wrapper.get('[aria-live="polite"]')
}

afterEach(() => {
  mounted?.unmount()
  mounted = undefined
  vi.unstubAllGlobals()
  vi.useRealTimers()
})

// Covers: FR-CNT-09
it('ContentEditor shows attempt number and elapsed time', async () => {
  vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval', 'Date'] })
  const stream = sse()
  serve(stream)
  const wrapper = render()
  await button(wrapper, 'Mesajları üret').trigger('click')
  stream.send('attempt', attempt(1))
  await flushPromises()
  expect(wrapper.text()).toContain('Deneme 1/3 · 0:00 / 3:00')

  await vi.advanceTimersByTimeAsync(72_000)
  stream.send('invalid', {
    n: 1,
    errors: [{ field: 'sms.body', message: "brief'te olmayan bir oran var: %35" }],
  })
  stream.send('attempt', attempt(2))
  await flushPromises()
  expect(wrapper.text()).toContain('Yeniden deneniyor · Deneme 2/3 · 1:12 / 3:00')
  expect(wrapper.text()).toContain('Doğrulanıyor')
})

// Covers: FR-CNT-09, FR-CNT-10
it('ContentEditor fills the fields live with worst-case counters', async () => {
  const stream = sse()
  serve(stream)
  const wrapper = render()
  await button(wrapper, 'Mesajları üret').trigger('click')
  stream.send('attempt', attempt(1))
  stream.send('delta', { field: 'sms.body', text: '{{first_name}}, sepetin' })
  await flushPromises()
  const sms = wrapper.get('[aria-label="SMS"]')
  expect(sms.text()).toContain('{{first_name}}, sepetin')
  // "Değerli müşterimiz" (18) is longer than "Muhammed Emin" (13): 18 + 9 + 40 footer.
  expect(sms.text()).toContain('67 / 160')
  stream.send('delta', { field: 'sms.body', text: ' seni bekliyor' })
  await flushPromises()
  expect(wrapper.get('[aria-label="SMS"]').text()).toContain(
    '{{first_name}}, sepetin seni bekliyor',
  )
})

// Covers: FR-CNT-10
it('ContentEditor shows the SMS parts the shared vectors expect', async () => {
  for (const c of vectors.screen.cases) {
    const stream = sse()
    serve(stream)
    const wrapper = render()
    await button(wrapper, 'Mesajları üret').trigger('click')
    stream.send('attempt', {
      ...attempt(1),
      render_context: { ...vectors.screen.render_context, longest_name: c.longest_name },
    })
    stream.send('delta', { field: 'sms.body', text: c.copy })
    await flushPromises()
    const sms = wrapper.get('[aria-label="SMS"]')
    expect(sms.text(), c.name).toContain(`${c.length} / 160`)
    expect(sms.get('[data-testid="sms-parts"]').text(), c.name).toContain(`${c.parts} SMS parçası`)
    expect(sms.get('[data-testid="sms-parts"]').text(), c.name).toContain(` ${c.units} birim;`)
    wrapper.unmount()
    mounted = undefined
    vi.unstubAllGlobals()
  }
  // The first case is the demo copy for the CASE brief with the seed's 30-rune name.
  const first = vectors.screen.cases[0]!
  expect(first.parts).toBe(2)
  const stream = sse()
  serve(stream)
  const wrapper = render()
  await button(wrapper, 'Mesajları üret').trigger('click')
  stream.send('attempt', {
    ...attempt(1),
    render_context: { ...vectors.screen.render_context, longest_name: first.longest_name },
  })
  stream.send('delta', { field: 'sms.body', text: first.copy })
  await flushPromises()
  expect(wrapper.get('[data-testid="sms-parts"]').text()).toBe(
    '2 SMS parçası: Türkçe GSM-7 ile 156 birim; tek parça 155 birim.',
  )
})

// Covers: FR-CNT-09
it('ContentEditor keeps approve disabled until validated', async () => {
  const stream = sse()
  serve(stream)
  const wrapper = render()
  expect(button(wrapper, 'Onaya geç').attributes('disabled')).toBeDefined()
  await button(wrapper, 'Mesajları üret').trigger('click')
  stream.send('attempt', attempt(1))
  stream.send('delta', { field: 'sms.body', text: copy.sms.body })
  stream.send('delta', { field: 'email.subject', text: copy.email.subject })
  stream.send('delta', { field: 'email.body', text: copy.email.body })
  await flushPromises()
  // Every field is full, but the backend has not said valid yet.
  expect(button(wrapper, 'Onaya geç').attributes('disabled')).toBeDefined()
  stream.send('validated', {
    content: copy,
    content_hash: 'h',
    attempts: 1,
    campaign: { id: 'c1', status: 'content_ready' },
  })
  await flushPromises()
  expect(button(wrapper, 'Onaya geç').attributes('disabled')).toBeUndefined()
  expect(wrapper.text()).toContain('1. denemede doğrulandı.')
  expect(wrapper.emitted('updated')).toHaveLength(1)
  // The preview shows the message as the worst-case recipient gets it.
  expect(wrapper.text()).toContain(
    'Değerli müşterimiz, sepetin seni bekliyor: %30 indirim! http://localhost:8080/r/xxxxxxxx',
  )
})

// Covers: FR-CNT-09
it('ContentEditor cancel stops the stream', async () => {
  const stream = sse()
  const fetchMock = serve(stream)
  const wrapper = render()
  await button(wrapper, 'Mesajları üret').trigger('click')
  stream.send('attempt', attempt(1))
  stream.send('delta', { field: 'sms.body', text: 'yarım met' })
  await flushPromises()
  await button(wrapper, 'İptal').trigger('click')
  await flushPromises()
  const signal = fetchMock.mock.calls[0]?.[1]?.signal
  expect(signal?.aborted).toBe(true)
  expect(wrapper.text()).toContain('Üretim durduruldu. Kaydedilen içerik yok.')
  expect(wrapper.text()).not.toContain('yarım met')
  expect(button(wrapper, 'Onaya geç').attributes('disabled')).toBeDefined()
})

// Covers: NFR-A11Y-01
it('ContentEditor announces attempt and validation through aria-live', async () => {
  const stream = sse()
  serve(stream)
  const wrapper = render()
  await button(wrapper, 'Mesajları üret').trigger('click')
  stream.send('attempt', attempt(1))
  stream.send('delta', { field: 'sms.body', text: 'Mer' })
  await flushPromises()
  expect(liveRegion(wrapper).text()).toBe('Claude mesajları yazıyor, deneme 1/3.')
  // A delta of the same field changes nothing; the next field completes the SMS.
  stream.send('delta', { field: 'sms.body', text: 'haba' })
  await flushPromises()
  expect(liveRegion(wrapper).text()).toBe('Claude mesajları yazıyor, deneme 1/3.')
  stream.send('delta', { field: 'email.subject', text: 'Konu' })
  await flushPromises()
  expect(liveRegion(wrapper).text()).toBe('Claude mesajları yazıyor, deneme 1/3. SMS tamamlandı.')
  stream.send('invalid', { n: 1, errors: [{ field: 'sms.body', message: 'x' }] })
  await flushPromises()
  expect(liveRegion(wrapper).text()).toContain('Metin kurallara uymadı: 1 sorun.')
  stream.send('attempt', attempt(2))
  await flushPromises()
  expect(liveRegion(wrapper).text()).toBe('Yeniden deneniyor, deneme 2/3.')
  stream.send('validated', { content: copy, content_hash: 'h', attempts: 2, campaign: {} })
  await flushPromises()
  expect(liveRegion(wrapper).text()).toBe('Mesajlar doğrulandı. Onaya geçebilirsiniz.')
})

// Covers: FR-CNT-09, FR-CNT-08
it('ContentEditor explains each failure and clears the partial text', async () => {
  const cases = [
    {
      code: 'generation_failed',
      title: 'Claude 3 denemede kurallara uyan bir metin yazamadı',
      errors: [{ field: 'sms.body', message: 'SMS 172 karakter; sınır 160' }],
      action: 'Yeniden üret',
    },
    {
      code: 'llm_refused',
      title: 'Claude bu brief için mesaj yazmayı reddetti',
      errors: [],
      action: "Brief'i düzenle",
    },
    {
      code: 'llm_timeout',
      title: 'Claude süresi içinde bitiremedi',
      errors: [],
      action: 'Yeniden üret',
    },
    {
      code: 'llm_unavailable',
      title: "Claude'a ulaşılamadı ya da yanıtı yarıda kesildi",
      errors: [],
      action: 'Yeniden üret',
    },
    {
      code: 'brief_changed',
      title: 'Brief bu sırada değişti',
      errors: [],
      action: 'Güncel durumu yükle',
    },
  ]
  for (const c of cases) {
    const stream = sse()
    serve(stream)
    const wrapper = render()
    await button(wrapper, 'Mesajları üret').trigger('click')
    stream.send('attempt', attempt(1))
    stream.send('delta', { field: 'sms.body', text: 'YARIM METİN' })
    await flushPromises()
    stream.send('failed', { code: c.code, message: 'sunucu', attempts: 3, errors: c.errors })
    stream.close()
    await flushPromises()
    const text = wrapper.text()
    expect(text, c.code).toContain(c.title)
    expect(text, c.code).toContain('Hiçbir şey kaydedilmedi.')
    expect(text, c.code).not.toContain('YARIM METİN')
    for (const e of c.errors) {
      expect(text, c.code).toContain(`SMS: ${e.message}`)
    }
    expect(wrapper.get('[role="alert"]').text()).toContain(c.title)
    const action = button(wrapper, c.action)
    if (c.code === 'brief_changed') {
      await action.trigger('click')
      expect(wrapper.emitted('reload')).toHaveLength(1)
    }
    expect(button(wrapper, 'Onaya geç').attributes('disabled'), c.code).toBeDefined()
    mounted?.unmount()
    mounted = undefined
  }

  // Refused before the LLM: the budget comes as an error answer, not a stream.
  vi.stubGlobal(
    'fetch',
    vi.fn(() =>
      Promise.resolve(
        new Response(
          JSON.stringify({
            code: 'sms_budget_too_small',
            message: "Kitledeki en uzun isimle SMS'e 24 karakter kalıyor; en az 30 gerekli.",
            details: {},
          }),
          {
            status: 422,
            headers: { 'Content-Type': 'application/json' },
          },
        ),
      ),
    ),
  )
  const wrapper = render()
  await button(wrapper, 'Mesajları üret').trigger('click')
  await flushPromises()
  expect(wrapper.text()).toContain("SMS'te metne yer kalmıyor")
  expect(wrapper.text()).toContain('24 karakter kalıyor')
  expect(wrapper.text()).toContain("Claude'a istek gönderilmedi.")
  // The same audience gives the same answer, so only editing the brief can help.
  button(wrapper, "Brief'i düzenle")
  expect(wrapper.findAll('button').some((b) => b.text() === 'Yeniden üret')).toBe(false)
})

// Covers: FR-CNT-09
it('ContentEditor keeps a rejected answer in red until the next attempt clears it', async () => {
  const stream = sse()
  serve(stream)
  const wrapper = render()
  await button(wrapper, 'Mesajları üret').trigger('click')
  stream.send('attempt', attempt(1))
  stream.send('delta', { field: 'sms.body', text: '{{first_name}}, %35 indirim! {{campaign_url}}' })
  stream.send('invalid', {
    n: 1,
    errors: [{ field: 'sms.body', message: "brief'te olmayan bir oran var: %35" }],
  })
  await flushPromises()
  const sms = () => wrapper.get('[aria-label="SMS"]')
  expect(sms().text()).toContain('%35 indirim')
  expect(sms().find('.content-field-text--invalid').exists()).toBe(true)
  expect(sms().text()).toContain("brief'te olmayan bir oran var: %35")

  stream.send('attempt', attempt(2))
  await flushPromises()
  expect(sms().text()).not.toContain('%35')
  expect(sms().find('.content-field-text--invalid').exists()).toBe(false)
  expect(wrapper.text()).toContain('Deneme 2/3')
})

// Covers: FR-CNT-09
it('ContentEditor shows what the campaign has after a newer generation supersedes it', async () => {
  for (const saved of [copy, null]) {
    const stream = sse()
    const fetchMock = vi.fn((url: string, init?: RequestInit) => {
      if (url.endsWith('/content') && (init?.method ?? 'GET') === 'GET') {
        return Promise.resolve(
          new Response(JSON.stringify({ content: saved, render_context: renderContext }), {
            status: 200,
            headers: { 'Content-Type': 'application/json' },
          }),
        )
      }
      return Promise.resolve(
        new Response(stream.body, {
          status: 200,
          headers: { 'Content-Type': 'text/event-stream' },
        }),
      )
    })
    vi.stubGlobal('fetch', fetchMock)
    const wrapper = render()
    await button(wrapper, 'Mesajları üret').trigger('click')
    stream.send('attempt', attempt(1))
    stream.send('delta', { field: 'sms.body', text: 'YARIM METİN' })
    stream.send('superseded', {})
    stream.close()
    await flushPromises()
    const text = wrapper.text()
    expect(text).toContain('Bu üretimin yerini daha yeni bir üretim aldı')
    expect(text).not.toContain('YARIM METİN')
    if (saved) {
      expect(text).toContain('Kampanyanın kayıtlı mesajları gösteriliyor.')
      expect(wrapper.get('[aria-label="SMS"]').text()).toContain(copy.sms.body)
      expect(button(wrapper, 'Onaya geç').attributes('disabled')).toBeUndefined()
    } else {
      expect(text).toContain('Yeni üretim başka bir sekmede sürüyor')
      expect(button(wrapper, 'Onaya geç').attributes('disabled')).toBeDefined()
    }
    mounted?.unmount()
    mounted = undefined
    vi.unstubAllGlobals()
  }
})

// Covers: FR-CNT-09
it('ContentEditor treats a stream that ends without a result as failed', async () => {
  const stream = sse()
  serve(stream)
  const wrapper = render()
  await button(wrapper, 'Mesajları üret').trigger('click')
  stream.send('attempt', attempt(1))
  stream.send('delta', { field: 'sms.body', text: 'YARIM' })
  stream.raw('event: delta\ndata: {"field":"sms.bo') // half an event, then the end
  stream.close()
  await flushPromises()
  expect(wrapper.text()).toContain('Bağlantı koptu')
  expect(wrapper.text()).toContain('Hiçbir şey kaydedilmedi.')
  expect(wrapper.text()).not.toContain('YARIM')
  button(wrapper, 'Yeniden üret')
})

// Covers: FR-CNT-13
it('ContentPreview renders markup as literal text', () => {
  const hostile = '<script>alert(1)</script><img src=x onerror=alert(2)> <b>kalın</b>'
  const wrapper = mount(ContentPreview, { props: { label: 'SMS', text: hostile } })
  expect(wrapper.find('script').exists()).toBe(false)
  expect(wrapper.find('img').exists()).toBe(false)
  expect(wrapper.find('b').exists()).toBe(false)
  expect(wrapper.text()).toContain(hostile)
  wrapper.unmount()
})
