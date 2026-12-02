import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { afterEach, expect, it, vi } from 'vitest'
import type { Campaign, ContentCopy, ContentView, Preview, RenderContext } from '../api/campaigns'
import ApprovalPanel from './ApprovalPanel.vue'
import ApprovalSummary from './ApprovalSummary.vue'

let mounted: VueWrapper | undefined

const renderContext: RenderContext = {
  longest_name: 'Abdurrahman Emin',
  sms_link: 'http://localhost:8080/r/xxxxxxxx',
  email_link:
    'https://shop.example.com/c/xxxxxxxx?utm_source=scc&utm_medium=email&utm_campaign=xxxxxxxx',
  sms_footer: '\nRET:ORNEK->0000 MERSIS:0000000000000000',
  email_footer:
    '\n\nÖrnek Gönderici (örnek veri) · MERSİS 0000000000000000\nE-posta listemizden çıkmak için: http://localhost:8080/api/unsubscribe/xxxxxxxxxxxxxxxxxxxxxx',
}

const copy: ContentCopy = {
  sms: { body: '{{first_name}}, sepetin seni bekliyor: %30 indirim! {{campaign_url}}' },
  email: { subject: '{{first_name}}, %30 indirim seni bekliyor', body: 'Merhaba {{first_name}},' },
}

function campaignWith(requested: string[]): Campaign {
  return {
    id: 'c1',
    brief: 'brief',
    status: 'content_ready',
    brief_revision: 1,
    rule: {},
    requested_channels: requested,
    content: copy,
    content_hash: 'h1',
    content_edited: false,
    audience_stage_seconds: 180,
  }
}

const preview: Preview = {
  campaign: campaignWith([]),
  attempts: 0,
  blocked: false,
  unsupported_criteria: [],
  description: { sentence: 'İstanbul’da yaşayanlar.', conditions: [] },
  counts: { sms: 312, email: 280 },
  as_of: '2026-11-30T14:05:00+03:00',
  zone: 'Europe/Istanbul',
}

const view: ContentView = { content: copy, content_hash: 'h1', render_context: renderContext }

function json(status: number, body: unknown) {
  return Promise.resolve(
    new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } }),
  )
}

/** Stubs fetch: the audience and the content as above, the approval as `approveAnswer`. */
function serve(approveAnswer: (init?: RequestInit) => Promise<Response>) {
  const fetchMock = vi.fn((url: string, init?: RequestInit) => {
    if (url.endsWith('/audience')) return json(200, preview)
    if (url.endsWith('/content')) return json(200, view)
    if (url.endsWith('/approve')) return approveAnswer(init)
    return json(404, { code: 'not_found', message: 'x' })
  })
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

// The dashboard that follows an approval has its own tests (SendDashboard.test.ts).
async function render(requested: string[]) {
  mounted = mount(ApprovalPanel, {
    props: { campaign: campaignWith(requested) },
    global: { stubs: { SendDashboard: true } },
  })
  await flushPromises()
  return mounted
}

function button(wrapper: VueWrapper, text: string) {
  const found = wrapper.findAll('button').find((b) => b.text() === text)
  if (!found) {
    throw new Error(`no button "${text}" in: ${wrapper.text()}`)
  }
  return found
}

function checkbox(wrapper: VueWrapper, label: string) {
  const row = wrapper.findAll('label.ui-checkbox').find((l) => l.text().startsWith(label))
  if (!row) {
    throw new Error(`no checkbox "${label}"`)
  }
  return row.get('input').element as HTMLInputElement
}

/** The radio of a choice, by its label: its input, to read or check. */
function radio(wrapper: VueWrapper, label: string) {
  const row = wrapper.findAll('label.ui-radio').find((l) => l.text() === label)
  if (!row) {
    throw new Error(`no radio "${label}"`)
  }
  return row.get<HTMLInputElement>('input')
}

afterEach(() => {
  mounted?.unmount()
  mounted = undefined
  vi.unstubAllGlobals()
})

// Covers: FR-AUD-10
it('ApprovalPanel preselects requested channels', async () => {
  serve(() => json(500, {}))
  let wrapper = await render(['sms'])
  expect(checkbox(wrapper, 'SMS').checked).toBe(true)
  expect(checkbox(wrapper, 'E-posta').checked).toBe(false)
  // Only the selected channel's message is shown as going out.
  expect(wrapper.find('[aria-label="SMS"]').exists()).toBe(true)
  expect(wrapper.find('[aria-label="E-posta"]').exists()).toBe(false)
  expect(wrapper.text()).toContain("Brief'te istenen kanallar seçili geldi.")
  // The counts were made when the step opened, and are made again on approval.
  expect(wrapper.text()).toContain('312')
  expect(wrapper.text()).toContain('onaylarken yeniden sayılır.')

  // The marketer can change it.
  await wrapper.findAll('label.ui-checkbox input')[1]!.setValue(true)
  expect(checkbox(wrapper, 'E-posta').checked).toBe(true)
  expect(wrapper.find('[aria-label="E-posta"]').exists()).toBe(true)

  // A brief that names no channel gets both.
  wrapper.unmount()
  wrapper = await render([])
  expect(checkbox(wrapper, 'SMS').checked).toBe(true)
  expect(checkbox(wrapper, 'E-posta').checked).toBe(true)
  mounted = wrapper
})

// The cost before the approval is given (the user's decisions, 2026-11-30 and
// 2026-12-01): an estimate, the people times the longest name's parts, said as one,
// and the label of who wrote the messages beside their heading. The exact count is
// made per message at send (S5).
// Covers: FR-CNT-10
it('ApprovalPanel estimates the SMS the approval sends on the longest name before it is given', async () => {
  serve(() => json(500, {}))
  let wrapper = await render([])
  // This copy goes out as one SMS for everyone.
  expect(wrapper.text()).toContain(
    'Onaylarsanız 312 kişiye SMS (en uzun isimle kişi başı 1, yaklaşık 312 SMS) ve 280 kişiye birer e-posta gönderilmek üzere sıraya alınır.',
  )
  const heading = wrapper.findAll('h2').find((h) => h.text() === 'Gidecek mesajlar')
  expect(heading?.element.parentElement?.textContent).toContain('Yapay zekâ ile hazırlandı')
  wrapper.unmount()

  // An emoji makes the SMS Unicode, two parts for the longest name: about 624.
  const twoParts: ContentView = {
    ...view,
    content: {
      ...copy,
      sms: { body: '{{first_name}}, sepetin seni bekliyor 😀 {{campaign_url}}' },
    },
  }
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string) =>
      url.endsWith('/audience')
        ? json(200, preview)
        : url.endsWith('/content')
          ? json(200, twoParts)
          : json(404, { code: 'not_found', message: 'x' }),
    ),
  )
  wrapper = await render(['sms'])
  expect(wrapper.text()).toContain(
    'Onaylarsanız 312 kişiye SMS (en uzun isimle kişi başı 2, yaklaşık 624 SMS) gönderilmek üzere sıraya alınır.',
  )
  mounted = wrapper
})

// Covers: FR-APR-03
it('ApprovalPanel shows current content on 409', async () => {
  const current = {
    ...campaignWith([]),
    content: {
      ...copy,
      sms: { body: '{{first_name}}, son gün yarın: %30 indirim! {{campaign_url}}' },
    },
    content_hash: 'h2',
  }
  const bodies: unknown[] = []
  let calls = 0
  serve((init) => {
    bodies.push(JSON.parse(String(init?.body)))
    calls++
    return calls === 1
      ? json(409, {
          code: 'content_changed',
          message: 'Mesajlar bu sırada başka bir yerde değişti.',
          details: { campaign: current },
        })
      : json(200, {
          approval: {
            id: 'a1',
            approved_at: '2026-11-30T14:07:00+03:00',
            zone: 'Europe/Istanbul',
            channels: ['sms', 'email'],
            preview_counts: { sms: 312, email: 280 },
            frozen_counts: { sms: 312, email: 280 },
            content_hash: 'h2',
            rule_hash: 'r',
            content: current.content,
          },
          campaign: { ...current, status: 'approved' },
        })
  })
  const wrapper = await render([])
  await button(wrapper, 'Onayla').trigger('click')
  await flushPromises()

  // The banner names the message that changed.
  expect(wrapper.text()).toContain('SMS bu sırada başka bir yerde değişti.')
  expect(wrapper.text()).toContain('Hiçbir şey onaylanmadı.')
  // The current copy replaces the one the marketer saw, rendered as it goes out.
  expect(wrapper.get('[aria-label="SMS"]').text()).toContain('son gün yarın')
  expect(bodies[0]).toMatchObject({ content_hash: 'h1', channels: ['sms', 'email'] })

  // Approving again names the copy now on screen.
  await button(wrapper, 'Onayla').trigger('click')
  await flushPromises()
  expect(bodies[1]).toMatchObject({ content_hash: 'h2', preview_counts: { sms: 312, email: 280 } })
  expect(wrapper.emitted('approved')).toHaveLength(1)
})

// Covers: FR-CNT-03
it('ApprovalPanel opens the message edit when the frozen audience makes it too long', async () => {
  serve(() =>
    json(422, {
      code: 'content_too_long',
      message: 'x',
      details: {
        errors: [{ field: 'sms.body', code: 'too_long', message: 'the note for the model' }],
        lengths: { 'sms.body': 163 },
      },
    }),
  )
  const wrapper = await render(['sms'])
  await button(wrapper, 'Onayla').trigger('click')
  await flushPromises()
  const opened = wrapper.emitted('editMessage')?.[0]?.[0] as { channel: string; notice: string }
  expect(opened.channel).toBe('sms')
  expect(opened.notice).toBe(
    'Onay anında kitlede daha uzun bir isim çıktı. Hiçbir şey onaylanmadı. SMS bu isimle 163 karakter oluyor; 3 karakter kısaltın.',
  )
  expect(wrapper.emitted('approved')).toBeUndefined()
})

// Covers: FR-APR-05
it('ApprovalPanel asks again with both counts when the audience grew', async () => {
  const bodies: Record<string, unknown>[] = []
  serve((init) => {
    bodies.push(JSON.parse(String(init?.body)))
    return bodies.length === 1
      ? json(409, {
          code: 'audience_changed',
          message: 'x',
          details: {
            preview_counts: { sms: 312, email: 280 },
            frozen_counts: { sms: 318, email: 280 },
            counted_at: '2026-11-30T14:07:00+03:00',
          },
        })
      : json(500, { code: 'internal', message: 'x' })
  })
  const wrapper = await render([])
  await button(wrapper, 'Onayla').trigger('click')
  await flushPromises()

  expect(wrapper.text()).toContain('Kitle onay anında yeniden sayıldı ve büyüdü.')
  expect(wrapper.text()).toContain('Hiçbir şey onaylanmadı.')
  const sms = wrapper.findAll('label.ui-checkbox')[0]!
  expect(sms.text()).toContain('318')
  expect(sms.text()).toContain('Gördüğünüz: 312 kişi.')
  expect(wrapper.text()).toContain('14:07 itibarıyla, onay anında yeniden sayıldı.')
  // The question replaces the usual actions until it is answered.
  expect(wrapper.findAll('button').some((b) => b.text() === 'Onayla')).toBe(false)

  // Approving again sends the counts the marketer has now seen.
  await button(wrapper, 'Yeni sayılarla onayla').trigger('click')
  await flushPromises()
  expect(bodies[1]).toMatchObject({ preview_counts: { sms: 318, email: 280 } })
})

// Covers: FR-APR-03
it('ApprovalPanel reloads when the campaign is no longer waiting for approval', async () => {
  serve(() =>
    json(409, {
      code: 'content_required',
      message: 'Önce mesajları üretin.',
      details: { campaign: { ...campaignWith([]), status: 'audience_ready', content: null } },
    }),
  )
  const wrapper = await render([])
  await button(wrapper, 'Onayla').trigger('click')
  await flushPromises()
  expect(wrapper.emitted('reload')).toHaveLength(1)
  expect(wrapper.emitted('approved')).toBeUndefined()
})

// Covers: FR-APR-05
it('ApprovalSummary asks again on audience_changed and shows both counts', async () => {
  const wrapper = mount(ApprovalSummary, {
    props: {
      mode: 'select',
      selected: ['sms', 'email'],
      counts: { sms: 318, email: 280 },
      previous: { sms: 312, email: 280 },
      countedAt: '2026-11-30T14:07:00+03:00',
      zone: 'Europe/Istanbul',
      recounted: true,
      changed: true,
    },
  })
  mounted = wrapper
  const text = wrapper.text()
  expect(text).toContain('Kitle onay anında yeniden sayıldı ve büyüdü.')
  expect(text).toContain('Hiçbir şey onaylanmadı. Yeni sayılarla onaylamak istiyor musunuz?')
  // The counts are in one place: each row the new count, and beside a changed one the
  // count the marketer saw; the time line says when the approval counted again.
  const rows = wrapper.findAll('label.ui-checkbox')
  expect(rows[0]!.text()).toContain('318')
  expect(rows[0]!.text()).toContain('Gördüğünüz: 312 kişi.')
  expect(rows[1]!.text()).toContain('280')
  expect(rows[1]!.text()).not.toContain('Gördüğünüz')
  expect(text).toContain('14:07 itibarıyla, onay anında yeniden sayıldı.')
  expect(text.match(/318/g)).toHaveLength(1)
  await button(wrapper, 'Yeni sayılarla onayla').trigger('click')
  expect(wrapper.emitted('approveAgain')).toHaveLength(1)

  // Once approved, the record keeps its time and, for a channel counted again, both
  // counts; the frozen counts themselves are in the send's lines (SendDashboard, the
  // user's decision on the ux-reviewer's U2, 2026-12-01).
  await wrapper.setProps({
    mode: 'approved',
    channels: ['sms', 'email'],
    counts: { sms: 309, email: 280 },
    previous: { sms: 312, email: 280 },
    countedAt: '2026-11-30T14:07:00+03:00',
    recounted: false,
    changed: false,
  })
  expect(wrapper.text()).toContain('Onaylandı')
  expect(wrapper.text()).toContain(
    'SMS: gördüğünüz 312 kişi; onay anında 309 kişi olarak yeniden sayıldı.',
  )
  expect(wrapper.text()).not.toContain('E-posta:')
  expect(wrapper.text()).toContain('30 Kasım 2026 14:07')
})

// Scheduled send (B-1, D-29). The step opens at 14:05 on 30 November, Istanbul time, by
// the server's clock (the count's time): the window is 14:10 that day to 14:05 on
// 7 December.

/** A 200 answer to the approval, scheduled at `sendAt` (RFC 3339) or sent on approval. */
function approvedAnswer(sendAt: string | null) {
  return json(200, {
    approval: {
      id: 'a1',
      approved_at: '2026-11-30T14:07:00+03:00',
      zone: 'Europe/Istanbul',
      channels: ['sms', 'email'],
      preview_counts: { sms: 312, email: 280 },
      frozen_counts: { sms: 312, email: 280 },
      content_hash: 'h1',
      rule_hash: 'r',
      content: copy,
      send_at: sendAt,
    },
    campaign: { ...campaignWith([]), status: 'approved' },
  })
}

/** The field of the send time, which only a later send has. */
const sendAtField = (w: VueWrapper) => w.find('input[type="datetime-local"]')

/** Runs `body` with the browser's zone set elsewhere: the times must not move. */
async function inAnotherZone(body: () => Promise<void>) {
  // Los Angeles is 8 hours behind UTC in December, Istanbul 3 hours ahead.
  vi.stubEnv('TZ', 'America/Los_Angeles')
  // The stub took: this page's own times are Los Angeles time now.
  expect(new Date('2026-12-01T12:00:00Z').getTimezoneOffset()).toBe(480)
  try {
    await body()
  } finally {
    vi.unstubAllEnvs()
  }
}

// Covers: B-1
it('ApprovalPanel approves for now by default, as before', async () => {
  const bodies: Record<string, unknown>[] = []
  serve((init) => {
    bodies.push(JSON.parse(String(init?.body)))
    return approvedAnswer(null)
  })
  const wrapper = await render([])
  expect(radio(wrapper, 'Hemen').element.checked).toBe(true)
  expect(radio(wrapper, 'İleri bir tarihte').element.checked).toBe(false)
  expect(sendAtField(wrapper).exists()).toBe(false)
  // The sentence and the request are the ones the approval always had.
  expect(wrapper.text()).toContain(
    've 280 kişiye birer e-posta gönderilmek üzere sıraya alınır. Sonra brief, kitle ve mesajlar değiştirilemez.',
  )
  expect(wrapper.text()).not.toContain('itibarıyla başlar')
  await button(wrapper, 'Onayla').trigger('click')
  await flushPromises()
  expect(bodies).toHaveLength(1)
  expect(Object.keys(bodies[0]!).sort()).toEqual(['channels', 'content_hash', 'preview_counts'])
  expect(wrapper.emitted('approved')).toHaveLength(1)
})

// Covers: B-1
it('ApprovalPanel sends the chosen date and time as typed, in Türkiye time', async () => {
  await inAnotherZone(async () => {
    const bodies: Record<string, unknown>[] = []
    serve((init) => {
      bodies.push(JSON.parse(String(init?.body)))
      return approvedAnswer('2026-12-03T09:30:00+03:00')
    })
    const wrapper = await render([])
    await radio(wrapper, 'İleri bir tarihte').setValue()
    const field = sendAtField(wrapper)
    // A time comes suggested, the next day at 10:00, with the window as its bounds.
    expect((field.element as HTMLInputElement).value).toBe('2026-12-01T10:00')
    expect(field.attributes('min')).toBe('2026-11-30T14:10')
    expect(field.attributes('max')).toBe('2026-12-07T14:05')
    expect(wrapper.text()).toContain(
      'Türkiye saati ile en az 5 dakika, en çok 7 gün sonrası seçilebilir.',
    )
    expect(wrapper.text()).not.toContain('Europe/Istanbul')

    await field.setValue('2026-12-03T09:30')
    // The time leads, and the sentence says that neither it nor a cancel can be undone.
    expect(wrapper.text()).toContain(
      "Onaylarsanız gönderim 3 Aralık Perşembe 09:30'da (Türkiye saati) başlar. 312 kişiye SMS (en uzun isimle kişi başı 1, yaklaşık 312 SMS) ve 280 kişiye birer e-posta gider. Kitle şimdi belirlenir ve o zamana kadar yalnızca izni geri alanlar çıkarılır. Onaydan sonra gönderim zamanı da dahil hiçbir şey değiştirilemez. Gönderim başlayana kadar iptal edebilirsiniz, ama iptal geri alınamaz.",
    )
    // The moment stays on one line, and so does "e-posta" (U3, U12).
    const kept = wrapper.findAll('.approval-keep').map((s) => s.text())
    expect(kept).toContain("3 Aralık Perşembe 09:30'da")
    expect(kept).toContain('e-posta')
    await button(wrapper, 'Onayla').trigger('click')
    await flushPromises()
    expect(bodies[0]).toMatchObject({ content_hash: 'h1', send_at: '2026-12-03T09:30' })
    expect(wrapper.emitted('approved')).toHaveLength(1)
  })
})

// Covers: B-1
it("ApprovalPanel shows the server's refusal of the chosen time", async () => {
  let calls = 0
  serve(() => {
    calls++
    return json(422, {
      code: 'send_at_too_soon',
      message: 'Gönderim zamanı en erken 5 dakika sonrası olabilir. Hiçbir şey onaylanmadı.',
      details: {
        earliest: '2026-11-30T14:26:00+03:00',
        latest: '2026-12-07T14:21:00+03:00',
        zone: 'Europe/Istanbul',
      },
    })
  })
  const wrapper = await render([])
  await radio(wrapper, 'İleri bir tarihte').setValue()
  const onayla = () => button(wrapper, 'Onayla')

  // A past time, one too close, or one too far ahead, is said under the field before
  // any request, each as what it is.
  await sendAtField(wrapper).setValue('2026-11-30T14:08')
  expect(wrapper.text()).toContain(
    'Bu zamana 5 dakikadan az kaldı. En erken 30 Kasım Pazartesi 14:10 seçilebilir.',
  )
  await sendAtField(wrapper).setValue('2026-11-30T13:00')
  expect(wrapper.text()).toContain('Bu zaman geçti. En erken 30 Kasım Pazartesi 14:10 seçilebilir.')
  expect(sendAtField(wrapper).attributes('aria-invalid')).toBe('true')
  expect(onayla().attributes('disabled')).toBeDefined()
  expect(wrapper.text()).toContain('Önce gönderim zamanını düzeltin.')
  await sendAtField(wrapper).setValue('2026-12-09T10:00')
  expect(wrapper.text()).toContain('En geç 7 Aralık Pazartesi 14:05 seçilebilir. Kitle onay anında')
  expect(calls).toBe(0)

  // The time passed while the step was open: the server refuses it, the field says
  // which times it takes now, and nothing was approved.
  await sendAtField(wrapper).setValue('2026-11-30T14:20')
  await onayla().trigger('click')
  await flushPromises()
  expect(calls).toBe(1)
  // The earliest time it names is later than the refused one (U1).
  expect(wrapper.text()).toContain(
    'Bu zamana 5 dakikadan az kaldı. Hiçbir şey onaylanmadı. En erken 30 Kasım Pazartesi 14:26 seçilebilir.',
  )
  expect(onayla().attributes('disabled')).toBeDefined()
  expect(wrapper.emitted('approved')).toBeUndefined()
  // A new time clears it.
  await sendAtField(wrapper).setValue('2026-11-30T15:00')
  expect(wrapper.text()).not.toContain('Hiçbir şey onaylanmadı. En erken')
  expect(onayla().attributes('disabled')).toBeUndefined()
})
