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
