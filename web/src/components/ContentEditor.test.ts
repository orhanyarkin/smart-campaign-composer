import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { afterEach, expect, it, vi } from 'vitest'
import type { Campaign, RenderContext } from '../api/campaigns'
import vectors from '../testdata/limits_vectors.json'
import ContentEditor from './ContentEditor.vue'
import ContentMessages from './ContentMessages.vue'
import ContentPreview from './ContentPreview.vue'

let mounted: VueWrapper | undefined

const renderContext: RenderContext = {
  longest_name: 'Muhammed Emin',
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

function hasButton(wrapper: VueWrapper, text: string) {
  return wrapper.findAll('button').some((b) => b.text() === text)
}

function liveRegion(wrapper: VueWrapper) {
  return wrapper.get('[aria-live="polite"]')
}

// The words written for the model or for us, which the marketer must never see on the
// content step (ui-taste "Writing for the marketer").
const INTERNAL = [
  '{{',
  'GSM',
  'Unicode',
  'birim',
  'parça',
  'Deneme',
  'Doğrulan',
  '/ 3:00',
  // The model comes from the configuration; the screen names no model or assistant.
  'Claude',
]

function expectNoInternalWords(text: string, context: string) {
  for (const word of INTERNAL) {
    expect(text, `${context}: "${word}"`).not.toContain(word)
  }
}

afterEach(() => {
  mounted?.unmount()
  mounted = undefined
  vi.unstubAllGlobals()
  vi.useRealTimers()
})

// Covers: FR-CNT-09
it('ContentEditor shows the elapsed time and the attempt in words beside the status', async () => {
  vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval', 'Date'] })
  const stream = sse()
  serve(stream)
  const wrapper = render()
  await button(wrapper, 'Mesajları üret').trigger('click')
  stream.send('attempt', attempt(1))
  await flushPromises()
  const status = () => wrapper.get('.content-status').text()
  expect(status()).toContain('Mesajlar yazılıyor')
  expect(status()).toContain('0 sn · en fazla 3 dakika')

  await vi.advanceTimersByTimeAsync(72_000)
  stream.send('invalid', {
    n: 1,
    errors: [{ field: 'sms.body', code: 'percent_not_in_brief', message: 'x' }],
  })
  stream.send('attempt', attempt(2))
  await flushPromises()
  expect(status()).toContain('Mesajlar yeniden yazılıyor')
  expect(status()).toContain('2. deneme · 1 dk 12 sn · en fazla 3 dakika')
  expectNoInternalWords(wrapper.text(), 'second attempt')
})

// Covers: FR-CNT-09, FR-CNT-13
it('ContentEditor fills the messages live as the recipient with the longest name gets them', async () => {
  const stream = sse()
  serve(stream)
  const wrapper = render()
  await button(wrapper, 'Mesajları üret').trigger('click')
  stream.send('attempt', attempt(1))
  // A placeholder cut in the middle is held back until it is complete.
  stream.send('delta', { field: 'sms.body', text: '{{first_name}}, sepetin {{campa' })
  await flushPromises()
  const sms = () => wrapper.get('[aria-label="SMS"]')
  expect(sms().text()).toContain('Muhammed Emin, sepetin')
  expect(sms().text()).not.toContain('{{')
  // The name the app fills in is marked apart from the written text, and one line says
  // what the marks mean.
  expect(sms().get('.content-preview-added').text()).toBe('Muhammed Emin')
  expect(wrapper.get('.content-legend').text()).toBe('Altı çizili ve gri yerleri uygulama ekler.')
  stream.send('delta', { field: 'sms.body', text: 'ign_url}}' })
  await flushPromises()
  expect(sms().text()).toContain('Muhammed Emin, sepetin http://localhost:8080/r/xxxxxxxx')
  // How many messages it goes out as waits for the checked copy.
  expect(sms().find('[data-testid="sms-parts"]').exists()).toBe(false)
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
    stream.send('validated', {
      content: { ...copy, sms: { body: c.copy } },
      content_hash: 'h',
      attempts: 1,
      campaign: {},
    })
    await flushPromises()
    const sms = wrapper.get('[aria-label="SMS"]')
    // The count says whom it was made on; a recipient without a name who takes more is
    // said on a line of its own, and its cause too.
    expect(sms.get('[data-testid="sms-parts"]').text(), c.name).toBe(
      c.longest_name === ''
        ? `${c.longest_parts} SMS olarak gidecek.`
        : `En uzun isimle ${c.longest_parts} SMS olarak gidecek.`,
    )
    if (c.longest_name !== '' && c.parts > c.longest_parts) {
      expect(sms.text(), c.name).toContain(`Adı kayıtlı olmayana ${c.parts} SMS olarak gidecek.`)
    }
    const lengthOf = c.longest_name === '' ? 'SMS' : 'En uzun isimle'
    expect(sms.text(), c.name).toContain(`${lengthOf} ${c.length} karakter, sınır 160.`)
    expectNoInternalWords(sms.text(), c.name)
    // An audience without names: the legend says the messages go without an address.
    if (c.longest_name === '') {
      expect(wrapper.get('.content-legend').text(), c.name).toContain(
        'Kitlede kayıtlı isim yok, mesajlar hitapsız gider.',
      )
    }
    wrapper.unmount()
    mounted = undefined
    vi.unstubAllGlobals()
  }
  // A copy with the seed's 30-rune name: 152 of 160
  // characters, but two messages, and the screen leads with that and says why.
  const first = vectors.screen.cases[0]!
  expect([first.length, first.parts]).toEqual([152, 2])
  const stream = sse()
  serve(stream)
  const wrapper = render()
  await button(wrapper, 'Mesajları üret').trigger('click')
  stream.send('attempt', {
    ...attempt(1),
    render_context: { ...vectors.screen.render_context, longest_name: first.longest_name },
  })
  stream.send('validated', {
    content: { ...copy, sms: { body: first.copy } },
    content_hash: 'h',
    attempts: 1,
    campaign: {},
  })
  await flushPromises()
  const sms = wrapper.get('[aria-label="SMS"]')
  expect(sms.get('[data-testid="sms-parts"]').classes()).toContain('content-cost')
  expect(sms.text()).toContain(
    "ç, ğ, ı ve ş gibi harfler SMS'te iki karakter yer tuttuğu için metin tek SMS'e sığmıyor.",
  )
  expect(sms.text()).toContain(
    'SMS sayısı kişinin ismine göre değişebilir. Kesin sayı gönderimde belli olur.',
  )
})

// Covers: FR-CNT-09
it('ContentEditor offers approval only once the copy is validated', async () => {
  const stream = sse()
  serve(stream)
  const wrapper = render()
  expect(hasButton(wrapper, 'Onaya geç')).toBe(false)
  await button(wrapper, 'Mesajları üret').trigger('click')
  stream.send('attempt', attempt(1))
  stream.send('delta', { field: 'sms.body', text: copy.sms.body })
  stream.send('delta', { field: 'email.subject', text: copy.email.subject })
  stream.send('delta', { field: 'email.body', text: copy.email.body })
  await flushPromises()
  // Every field is full, but the backend has not said valid yet.
  expect(hasButton(wrapper, 'Onaya geç')).toBe(false)
  stream.send('validated', {
    content: copy,
    content_hash: 'h',
    attempts: 1,
    campaign: { id: 'c1', status: 'content_ready' },
  })
  await flushPromises()
  expect(button(wrapper, 'Onaya geç').attributes('disabled')).toBeUndefined()
  // The primary action comes first in its row.
  expect(wrapper.findAll('.content-actions button').map((b) => b.text())).toEqual([
    'Onaya geç',
    'Yeniden üret',
  ])
  expect(wrapper.get('.content-status').text()).toContain('Kontrolden geçti')
  expect(wrapper.get('.content-status').text()).toContain('1. denemede geçti ve kaydedildi.')
  expect(wrapper.emitted('updated')).toHaveLength(1)
  // The message as the worst-case recipient gets it, footer included.
  expect(wrapper.get('[aria-label="SMS"]').text()).toContain(
    'Muhammed Emin, sepetin seni bekliyor: %30 indirim! http://localhost:8080/r/xxxxxxxx',
  )
  expect(wrapper.get('[aria-label="SMS"] .content-preview-footer').text()).toBe(
    'RET:ORNEK->0000 MERSIS:0000000000000000',
  )
  // The email's subject stands apart from its body.
  const subject = wrapper.get('[aria-label="E-posta"] .content-preview-subject')
  expect(subject.get('.t-label').text()).toBe('Konu')
  expect(subject.get('.content-preview-subject-text').text()).toBe(
    'Muhammed Emin, %30 indirim seni bekliyor',
  )
  expectNoInternalWords(wrapper.text(), 'validated')
  // One plain label says the messages were written by AI: the page puts it beside the
  // title, so the editor only says that messages are shown, and not edited.
  expect(wrapper.find('.content-origin').exists()).toBe(false)
  expect(wrapper.emitted('origin')?.at(-1)).toEqual([false])
  // Regenerating clears the saved copy at once, and the screen says so beside the button.
  expect(wrapper.get('.content-warning').text()).toBe(
    'Yeniden üretirseniz kayıtlı mesajlar silinir. Yeni mesajlar kontrolden geçmezse hiç mesaj kalmaz.',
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
  expect(wrapper.text()).toContain('Durduruldu. Hiçbir şey kaydedilmedi.')
  expect(wrapper.text()).not.toContain('yarım met')
  expect(hasButton(wrapper, 'Onaya geç')).toBe(false)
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
  expect(liveRegion(wrapper).text()).toBe('Mesajlar yazılıyor.')
  // A delta of the same field changes nothing; the next field completes the SMS.
  stream.send('delta', { field: 'sms.body', text: 'haba' })
  await flushPromises()
  expect(liveRegion(wrapper).text()).toBe('Mesajlar yazılıyor.')
  stream.send('delta', { field: 'email.subject', text: 'Konu' })
  await flushPromises()
  expect(liveRegion(wrapper).text()).toBe('Mesajlar yazılıyor. SMS tamamlandı.')
  stream.send('invalid', { n: 1, errors: [{ field: 'sms.body', code: 'too_long', message: 'x' }] })
  await flushPromises()
  expect(liveRegion(wrapper).text()).toBe('Mesajlar kurallara uymadı, yeniden yazılıyor.')
  stream.send('attempt', attempt(2))
  await flushPromises()
  expect(liveRegion(wrapper).text()).toBe('Mesajlar yeniden yazılıyor.')
  stream.send('validated', { content: copy, content_hash: 'h', attempts: 2, campaign: {} })
  await flushPromises()
  expect(liveRegion(wrapper).text()).toBe('Mesajlar kontrolden geçti. Onaya geçebilirsiniz.')
})

// Covers: FR-CNT-09, FR-CNT-08
it('ContentEditor explains each failure and clears the partial text', async () => {
  const cases = [
    {
      code: 'generation_failed',
      title: '3 denemede kurallara uyan mesajlar yazılamadı.',
      errors: [
        { field: 'sms.body', code: 'too_long', message: 'SMS 172 karakter; sınır 160' },
        { field: 'sms.body', code: 'sms_circumflex', message: "SMS'te 1 şapkalı harf var; yazın" },
        { field: 'email.subject', code: 'something_new', message: 'yeni bir kural' },
      ],
      problems: [
        'SMS 160 karakteri aşıyordu.',
        "SMS'te şapkalı bir harf (â, î, û) vardı. Bu, SMS sayısını artırır.",
        'E-posta konusu bir kurala uymuyordu.',
      ],
      actions: ['Yeniden üret', "Brief'i düzenle"],
    },
    {
      code: 'llm_refused',
      title: 'Bu brief için mesaj yazma isteği reddedildi.',
      errors: [],
      problems: [],
      actions: ["Brief'i düzenle", 'Yeniden üret'],
    },
    {
      code: 'llm_timeout',
      title: 'Yanıt süresi içinde gelmedi.',
      errors: [],
      problems: [],
      actions: ['Yeniden üret'],
    },
    {
      code: 'llm_unavailable',
      title: 'Yapay zekâ hizmetine ulaşılamadı ya da yanıt yarıda kesildi.',
      errors: [],
      problems: [],
      actions: ['Yeniden üret'],
    },
    {
      // A retry does not help until the configuration is fixed: no primary action (B1).
      code: 'llm_rejected',
      title: 'Teknik bir sorun oluştu.',
      body: 'Hiçbir şey kaydedilmedi. Teknik ekibe haber verin.',
      errors: [],
      problems: [],
      actions: ['Yeniden üret'],
      noPrimary: true,
    },
    {
      code: 'brief_changed',
      title: 'Brief bu sırada değişti.',
      errors: [],
      problems: [],
      actions: ['Güncel durumu yükle'],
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
    expect(wrapper.get('[role="alert"]').text(), c.code).toContain(c.title)
    expect(text, c.code).toContain('Hiçbir şey kaydedilmedi.')
    expect(text, c.code).not.toContain('YARIM METİN')
    // The problems in the marketer's words; the notes written for the model never show.
    expect(wrapper.findAll('[role="alert"] li').map((li) => li.text())).toEqual(c.problems)
    for (const e of c.errors) {
      expect(text, c.code).not.toContain(e.message)
    }
    expect(wrapper.findAll('.content-actions button').map((b) => b.text())).toEqual(c.actions)
    if ('body' in c) {
      expect(wrapper.get('[role="alert"]').text(), c.code).toContain(c.body)
    }
    expect(wrapper.findAll('.content-actions .ui-button--primary').length, c.code).toBe(
      'noPrimary' in c ? 0 : 1,
    )
    if (c.code === 'brief_changed') {
      await button(wrapper, 'Güncel durumu yükle').trigger('click')
      expect(wrapper.emitted('reload')).toHaveLength(1)
    }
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
            message:
              "Kitledeki en uzun isimle SMS'e 24 karakter kalıyor. Mesaj için en az 30 karakter gerekli.",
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
  expect(wrapper.text()).toContain("SMS'te metne yer kalmıyor.")
  expect(wrapper.text()).toContain('24 karakter kalıyor')
  expect(wrapper.text()).toContain('Mesaj yazımı başlatılmadı.')
  // The same audience gives the same answer, so only editing the brief can help.
  expect(wrapper.findAll('.content-actions button').map((b) => b.text())).toEqual([
    "Brief'i düzenle",
  ])
})

// Covers: FR-CNT-09
it('ContentEditor shows a rejected answer dimmed, not as an error, while it is rewritten', async () => {
  const stream = sse()
  serve(stream)
  const wrapper = render()
  await button(wrapper, 'Mesajları üret').trigger('click')
  stream.send('attempt', attempt(1))
  stream.send('delta', { field: 'sms.body', text: '{{first_name}}, %35 indirim! {{campaign_url}}' })
  stream.send('invalid', {
    n: 1,
    errors: [
      {
        field: 'sms.body',
        code: 'percent_not_in_brief',
        message: "brief'te olmayan bir oran var: %35; yalnızca brief'teki oranları kullanın",
      },
    ],
  })
  await flushPromises()
  const sms = () => wrapper.get('[aria-label="SMS"]')
  // The text stays, dimmed, and the status says Claude is on it; nothing is red, and
  // the repair note written for the model is not shown.
  expect(sms().text()).toContain('%35 indirim')
  expect(sms().find('.content-preview--dimmed').exists()).toBe(true)
  expect(wrapper.get('.content-status').text()).toContain(
    'Mesajlar kurallara uymadı, yeniden yazılıyor',
  )
  expect(wrapper.get('.content-status .ui-status').classes()).toContain('ui-status--info')
  expect(wrapper.find('[role="alert"]').exists()).toBe(false)
  // Muted text keeps one meaning (added by the app): the legend goes, and each box says
  // in words that its draft will not be used.
  expect(wrapper.find('.content-legend').exists()).toBe(false)
  expect(sms().text()).toContain('Bu taslak kullanılmayacak.')
  expect(wrapper.text()).not.toContain('yalnızca brief')

  stream.send('attempt', attempt(2))
  await flushPromises()
  expect(sms().text()).not.toContain('%35')
  expect(sms().find('.content-preview--dimmed').exists()).toBe(false)
  expect(wrapper.get('.content-status').text()).toContain('2. deneme')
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
    expect(text).toContain('Mesajlar başka bir yerde yeniden üretildi.')
    expect(text).not.toContain('YARIM METİN')
    if (saved) {
      expect(text).toContain('Kampanyanın kayıtlı mesajları gösteriliyor.')
      expect(wrapper.get('[aria-label="SMS"]').text()).toContain(
        'Muhammed Emin, sepetin seni bekliyor',
      )
      expect(button(wrapper, 'Onaya geç').attributes('disabled')).toBeUndefined()
    } else {
      expect(text).toContain('Yeni üretim başka bir sekmede sürüyor')
      expect(hasButton(wrapper, 'Onaya geç')).toBe(false)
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
  expect(wrapper.text()).toContain('Bağlantı koptu.')
  expect(wrapper.text()).toContain('Hiçbir şey kaydedilmedi.')
  expect(wrapper.text()).not.toContain('YARIM')
  button(wrapper, 'Yeniden üret')
})

// Covers: FR-CNT-13
it('ContentPreview renders markup as literal text', () => {
  const hostile = '<script>alert(1)</script><img src=x onerror=alert(2)> <b>kalın</b>'
  const wrapper = mount(ContentPreview, {
    props: {
      subject: [{ kind: 'text', text: hostile }],
      body: [
        { kind: 'text', text: hostile },
        { kind: 'name', text: hostile },
      ],
    },
  })
  expect(wrapper.find('script').exists()).toBe(false)
  expect(wrapper.find('img').exists()).toBe(false)
  expect(wrapper.find('b').exists()).toBe(false)
  expect(wrapper.text()).toContain(hostile)
  wrapper.unmount()
})

// Covers: FR-CNT-13
it('ContentEditor renders the messages without the address when the marketer picks a recipient without a name', async () => {
  const stream = sse()
  serve(stream)
  const wrapper = render()
  await button(wrapper, 'Mesajları üret').trigger('click')
  stream.send('attempt', {
    ...attempt(1),
    render_context: { ...renderContext, longest_name: 'Abdurrahman Muhammed Emin' },
  })
  stream.send('validated', { content: copy, content_hash: 'h', attempts: 1, campaign: {} })
  await flushPromises()
  const sms = () => wrapper.get('[aria-label="SMS"]')
  const subject = () => wrapper.get('.content-preview-subject')
  const parts = sms().get('[data-testid="sms-parts"]').text()
  expect(sms().text()).toContain('Abdurrahman Muhammed Emin, sepetin')
  expect(button(wrapper, 'En uzun isimle').attributes('aria-pressed')).toBe('true')

  await button(wrapper, 'Adı kayıtlı olmayana').trigger('click')
  expect(button(wrapper, 'Adı kayıtlı olmayana').attributes('aria-pressed')).toBe('true')
  // No stand-in name: the address goes with its comma, and the next word opens the
  // sentence (D-23).
  expect(sms().text()).toContain('Sepetin seni bekliyor: %30 indirim!')
  expect(sms().text()).not.toContain('Abdurrahman')
  expect(subject().text()).toContain('%30 indirim seni bekliyor')
  expect(wrapper.get('[aria-label="E-posta"] .content-preview-text').text()).toMatch(
    /^Merhaba,\n\nSon gün 5 Aralık\./,
  )
  // The cost stays the worst case of both recipients.
  expect(sms().get('[data-testid="sms-parts"]').text()).toBe(parts)
  expect(parts).toBe('En uzun isimle 1 SMS olarak gidecek.')

  await button(wrapper, 'En uzun isimle').trigger('click')
  expect(sms().text()).toContain('Abdurrahman Muhammed Emin, sepetin')
})

// Covers: FR-CNT-11
it('ContentEditor asks before regenerating edited messages', async () => {
  const stream = sse()
  const fetchMock = vi.fn((url: string, init?: RequestInit) => {
    if (url.endsWith('/content') && (init?.method ?? 'GET') === 'GET') {
      return Promise.resolve(
        new Response(
          JSON.stringify({ content: copy, content_hash: 'h1', render_context: renderContext }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        ),
      )
    }
    init?.signal?.addEventListener('abort', () => stream.error(init.signal?.reason))
    return Promise.resolve(
      new Response(stream.body, { status: 200, headers: { 'Content-Type': 'text/event-stream' } }),
    )
  })
  vi.stubGlobal('fetch', fetchMock)
  mounted = mount(ContentEditor, {
    props: { campaignId: 'c1', stageSeconds: 180, hasContent: true, edited: true },
  })
  const wrapper = mounted
  await flushPromises()
  // The page's label says the messages were edited (ContentOrigin beside the title).
  expect(wrapper.emitted('origin')?.at(-1)).toEqual([true])
  // Rule A binds generated copy only, so the checks list does not claim it.
  expect(wrapper.text()).not.toContain('SMS sayısını artıran karakterler')

  await button(wrapper, 'Yeniden üret').trigger('click')
  expect(fetchMock).toHaveBeenCalledTimes(1)
  expect(wrapper.text()).toContain('Yeniden üretirseniz elle düzenlediğiniz mesajlar silinir.')
  await button(wrapper, 'Vazgeç').trigger('click')
  expect(hasButton(wrapper, 'Onaya geç')).toBe(true)
  expect(fetchMock).toHaveBeenCalledTimes(1)

  await button(wrapper, 'Yeniden üret').trigger('click')
  await button(wrapper, 'Yine de yeniden üret').trigger('click')
  await flushPromises()
  expect(fetchMock).toHaveBeenCalledTimes(2)
  expect(fetchMock.mock.calls[1]![0]).toBe('/api/campaigns/c1/content/generate')
})

// The copy changed in another tab while the marketer edited it. The copy shown is then
// edited too, by someone else, so the status no longer says the marketer's edit was
// saved (the ux-reviewer's U1, 11b-copy-and-docs).
// Covers: FR-CNT-11
it('ContentEditor never says an edit was saved when the copy changed elsewhere', async () => {
  vi.stubGlobal(
    'fetch',
    vi.fn(() =>
      Promise.resolve(
        new Response(
          JSON.stringify({ content: copy, content_hash: 'h1', render_context: renderContext }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        ),
      ),
    ),
  )
  mounted = mount(ContentEditor, {
    props: { campaignId: 'c1', stageSeconds: 180, hasContent: true, edited: false },
  })
  const wrapper = mounted
  await flushPromises()
  const campaign: Campaign = {
    id: 'c1',
    brief: 'b',
    status: 'content_ready',
    brief_revision: 1,
    rule: null,
    requested_channels: [],
    content: copy,
    content_hash: 'h2',
    content_edited: true,
    audience_stage_seconds: 180,
  }
  const messages = wrapper.findComponent(ContentMessages)

  messages.vm.$emit('saved', campaign)
  await flushPromises()
  expect(wrapper.text()).toContain('Değişikliğiniz kaydedildi.')

  messages.vm.$emit('conflict', { ...campaign, content_hash: 'h3' }, 'content_changed')
  await flushPromises()
  expect(wrapper.text()).toContain(
    'Mesajlar bu sırada başka bir yerde değişti. Değişikliğiniz kaydedilmedi. Güncel hâli gösteriliyor.',
  )
  expect(wrapper.text()).not.toContain('Değişikliğiniz kaydedildi.')
  // The status adds no save word at all: the banner says what is shown (round 2).
  expect(wrapper.text()).not.toContain('Kaydedildi.')
  expect(wrapper.get('.content-status').text()).toBe('Kontrolden geçti')
})

// Covers: FR-CNT-03
it('ContentEditor opens the message edit the approval asks for, once', async () => {
  const stream = sse()
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      if (url.endsWith('/content') && (init?.method ?? 'GET') === 'GET') {
        return Promise.resolve(
          new Response(
            JSON.stringify({ content: copy, content_hash: 'h1', render_context: renderContext }),
            { status: 200, headers: { 'Content-Type': 'application/json' } },
          ),
        )
      }
      init?.signal?.addEventListener('abort', () => stream.error(init.signal?.reason))
      return Promise.resolve(
        new Response(stream.body, {
          status: 200,
          headers: { 'Content-Type': 'text/event-stream' },
        }),
      )
    }),
  )
  const notice =
    'Onay anında kitlede daha uzun bir isim çıktı. Hiçbir şey onaylanmadı. SMS bu isimle 163\u00a0karakter oluyor, sınır 160. Metni 3\u00a0karakter kısaltın.'
  mounted = mount(ContentEditor, {
    props: {
      campaignId: 'c1',
      stageSeconds: 180,
      hasContent: true,
      openEdit: { channel: 'sms', notice },
      // The page that owns the edit drops it once it is spent.
      onOpenSpent: () => mounted?.setProps({ openEdit: null }),
    },
    attachTo: document.body,
  })
  const wrapper = mounted
  await flushPromises()
  // The SMS edit is open and has the focus, and it says why.
  const field = wrapper.get('[aria-label="SMS"] textarea')
  expect(document.activeElement).toBe(field.element)
  expect(wrapper.text()).toContain(notice)

  // Once closed it is spent: a new generation does not open it again, and "İptal" is there.
  await button(wrapper, 'Vazgeç').trigger('click')
  expect(wrapper.find('textarea').exists()).toBe(false)
  // Closing spends it at once, so a remount (the brief edit and back) does not reopen it.
  expect(wrapper.emitted('openSpent')).toHaveLength(1)
  await button(wrapper, 'Yeniden üret').trigger('click')
  stream.send('attempt', attempt(1))
  await flushPromises()
  expect(hasButton(wrapper, 'İptal')).toBe(true)
  stream.send('validated', { content: copy, content_hash: 'h2', attempts: 1, campaign: {} })
  await flushPromises()
  expect(wrapper.find('textarea').exists()).toBe(false)
  expect(wrapper.text()).not.toContain(notice)
})
