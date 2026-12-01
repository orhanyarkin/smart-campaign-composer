import { flushPromises, mount, RouterLinkStub, type VueWrapper } from '@vue/test-utils'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import type { ChannelStats, SendStats } from '../api/campaigns'
import SendProgress from './SendProgress.vue'

let mounted: VueWrapper | undefined

const APPROVED = '2026-12-01T10:58:00+03:00'

function channel(
  c: Partial<ChannelStats> & Pick<ChannelStats, 'channel' | 'frozen'>,
): ChannelStats {
  return {
    queued: 0,
    retrying: 0,
    sending: 0,
    accepted: 0,
    failed: 0,
    failed_validation: 0,
    skipped_no_consent: 0,
    unknown: 0,
    ...c,
  }
}

function stats(s: Partial<SendStats> & Pick<SendStats, 'status' | 'channels'>): SendStats {
  return {
    zone: 'Europe/Istanbul',
    now: new Date().toISOString(),
    approved_at: APPROVED,
    last_sent_at: null,
    completed_at: null,
    ...s,
  }
}

/** Stubs fetch so that each stats request gets the next answer, the last one again. */
function serve(...answers: (SendStats | number)[]) {
  let n = 0
  const fetchMock = vi.fn((url: string) => {
    expect(url).toBe('/api/campaigns/c1/stats')
    const answer = answers[Math.min(n, answers.length - 1)]
    n++
    if (typeof answer === 'number') {
      return Promise.resolve(
        new Response(JSON.stringify({ code: 'unavailable', message: 'x' }), { status: answer }),
      )
    }
    return Promise.resolve(
      new Response(JSON.stringify(answer), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      }),
    )
  })
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

function render() {
  mounted = mount(SendProgress, {
    props: { campaignId: 'c1', frozen: { sms: 246, email: 286 }, channels: ['sms', 'email'] },
    global: { stubs: { RouterLink: RouterLinkStub } },
  })
  return mounted
}

beforeEach(() => {
  vi.useFakeTimers({
    toFake: ['setTimeout', 'clearTimeout', 'setInterval', 'clearInterval', 'Date'],
  })
  // Twelve seconds after the approval.
  vi.setSystemTime(new Date('2026-12-01T07:58:12Z'))
})

afterEach(() => {
  mounted?.unmount()
  mounted = undefined
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

// Covers: FR-SND-09
it('SendProgress shows one line of progress while the campaign sends', async () => {
  const fetchMock = serve(
    stats({
      status: 'approved',
      channels: [
        channel({ channel: 'sms', frozen: 246, queued: 246, sms_sent: 0 }),
        channel({ channel: 'email', frozen: 286, queued: 286 }),
      ],
    }),
    stats({
      status: 'sending',
      last_sent_at: '2026-12-01T10:58:13+03:00',
      channels: [
        channel({
          channel: 'sms',
          frozen: 246,
          queued: 30,
          retrying: 4,
          sending: 12,
          accepted: 200,
          sms_sent: 205,
        }),
        channel({ channel: 'email', frozen: 286, queued: 174, accepted: 112 }),
      ],
    }),
  )
  const wrapper = render()
  await flushPromises()
  // Before the worker reaches it: a status, how long it has waited, and that nothing went.
  expect(wrapper.text()).toContain('Sırada')
  expect(wrapper.text()).toContain('onaydan bu yana 12 sn')
  expect(wrapper.text()).toContain(
    'SMS 246 kişiye, e-posta 286 kişiye gönderilmek üzere sırada; henüz hiçbir şey gönderilmedi.',
  )

  await vi.advanceTimersByTimeAsync(2000)
  await flushPromises()
  expect(fetchMock).toHaveBeenCalledTimes(2)
  // One line, per channel, in people; the time is the last message's, so a stall shows.
  expect(wrapper.text()).toContain('Gönderiliyor')
  expect(wrapper.text()).toContain('son gönderim az önce')
  expect(wrapper.text()).toContain(
    'SMS 246 kişiden 200 kişiye, e-posta 286 kişiden 112 kişiye gönderildi.',
  )
  // Two sentences of one muted line, with the space between them.
  expect(wrapper.text()).toContain('ayrıca bildirilmiyor. SMS 4 kişiye yeniden denenecek.')
  expect(wrapper.text()).toContain('“Gönderildi”, sağlayıcının mesajı kabul ettiği anlamına gelir')
  expect(wrapper.find('dl').exists()).toBe(false)
  // The status word is announced; the count, which changes every 2 s, is not.
  expect(wrapper.get('[aria-live="polite"]').text()).toBe('Gönderiliyor')

  // It keeps asking while the campaign sends.
  await vi.advanceTimersByTimeAsync(2000)
  expect(fetchMock).toHaveBeenCalledTimes(3)
})

// Covers: FR-SND-09
it('SendProgress shows the outcome per channel and the SMS that went out', async () => {
  const fetchMock = serve(
    stats({
      status: 'completed',
      last_sent_at: '2026-12-01T11:00:02+03:00',
      completed_at: '2026-12-01T11:00:03+03:00',
      channels: [
        channel({
          channel: 'sms',
          frozen: 246,
          accepted: 240,
          failed: 3,
          skipped_no_consent: 2,
          failed_validation: 1,
          sms_sent: 251,
        }),
        channel({ channel: 'email', frozen: 286, accepted: 286 }),
      ],
    }),
  )
  const wrapper = render()
  await flushPromises()
  const text = wrapper.text()
  expect(wrapper.get('[aria-live="polite"]').text()).toBe('Tamamlandı')
  expect(wrapper.find('.ui-status--success').exists()).toBe(true)
  expect(text).toContain('1 Aralık 2026 11:00')
  // Per channel, one line: the approved people, how many got it (and the SMS that went
  // out, counted per message as sent), how many did not (the user's decision on U2).
  expect(wrapper.findAll('.t-lead').map((l) => l.text())).toEqual([
    'SMS: onaylanan 246 kişiden 240 kişiye 251 SMS gönderildi, 6 kişiye gönderilmedi.',
    'E-posta: onaylanan 286 kişinin hepsine gönderildi.',
  ])
  expect(text).toContain(
    'Bazı alıcıların adındaki harfler yüzünden mesaj birden fazla SMS olarak gitti.',
  )
  // What did not go out: each way apart, quieter, with its reason.
  expect(text).toContain(
    'Gönderilmeyen kişiler ve nedenleri aşağıda; bu kişilere yeniden gönderilmez.',
  )
  const rows = wrapper.findAll('.ui-figure').map((r) => r.text())
  expect(rows).toHaveLength(3)
  expect(rows[0]).toContain('SMS gönderilemedi')
  expect(rows[0]).toContain('3')
  expect(rows[1]).toContain('SMS sınırı aştı')
  expect(rows[1]).toContain('kısaltılmadı ve gönderilmedi')
  expect(rows[2]).toContain('SMS izni geri çekildi')
  expect(text).not.toContain('E-posta gönderilemedi')
  expect(wrapper.findAll('.ui-figure--quiet')).toHaveLength(3)
  // A count stays on one line with its word, and "e-posta" whole (U12).
  expect(wrapper.findAll('.send-progress-keep').map((k) => k.text())).toContain('251 SMS')
  // "Gönderildi" says what is known, no more; and the flow ends with its next action.
  expect(text).toContain('alıcıya ulaşıp ulaşmadığı ayrıca bildirilmiyor.')
  const next = wrapper.getComponent(RouterLinkStub)
  expect(next.props('to')).toBe('/')
  expect(next.text()).toBe('Yeni kampanya başlat')

  // A completed send is not asked for again.
  await vi.advanceTimersByTimeAsync(10_000)
  expect(fetchMock).toHaveBeenCalledTimes(1)
})

// Covers: FR-SND-09
// A send that ended with most of a channel not sent is not shown as a plain success
// (the ux-reviewer's U11): the same word, in the warning tone, not red.
it('SendProgress warns when most of a channel did not go out', async () => {
  serve(
    stats({
      status: 'completed',
      completed_at: '2026-12-01T11:00:03+03:00',
      channels: [
        channel({ channel: 'sms', frozen: 246, accepted: 12, failed: 234, sms_sent: 12 }),
        channel({ channel: 'email', frozen: 286, accepted: 0, failed: 280, unknown: 6 }),
      ],
    }),
  )
  const wrapper = render()
  await flushPromises()
  expect(wrapper.find('.ui-status--warning').text()).toBe('Tamamlandı')
  expect(wrapper.find('.ui-status--danger').exists()).toBe(false)
  expect(wrapper.findAll('.t-lead').map((l) => l.text())).toEqual([
    'SMS: onaylanan 246 kişiden 12 kişiye 12 SMS gönderildi, 234 kişiye gönderilmedi.',
    'E-posta: onaylanan 286 kişiden 280 kişiye gönderilmedi, 6 kişinin sonucu bilinmiyor.',
  ])
  // An outcome that stayed unknown may have gone out: its own row, never "gönderilemedi"
  // (FR-SND-06, the user's decision, 2026-12-01).
  const unknownRow = wrapper
    .findAll('.ui-figure')
    .find((r) => r.text().includes('E-posta sonucu bilinmiyor'))
  expect(unknownRow?.text()).toContain('mesaj gitmiş olabilir')
  expect(wrapper.text()).toContain('Gönderilmeyen ya da sonucu bilinmeyen kişiler')
})

// Covers: FR-SND-09
it('SendProgress says the send goes on when its state cannot be fetched', async () => {
  serve(
    stats({
      status: 'sending',
      last_sent_at: '2026-12-01T10:58:11+03:00',
      channels: [
        channel({ channel: 'sms', frozen: 246, queued: 46, accepted: 200, sms_sent: 200 }),
      ],
    }),
    503,
  )
  const wrapper = render()
  await flushPromises()
  expect(wrapper.text()).toContain('SMS 246 kişiden 200 kişiye gönderildi.')

  await vi.advanceTimersByTimeAsync(8000)
  await flushPromises()
  // What it means for the send comes first; the last numbers stay, marked as last known,
  // with how old they are (U4, U13).
  expect(wrapper.get('[aria-live="polite"]').text()).toBe('Durum alınamıyor')
  expect(wrapper.text()).toContain('son bilgi 8 sn önce')
  expect(wrapper.text()).toContain('Gönderim bundan etkilenmez; durum gelince burada görünür.')
  expect(wrapper.text()).toContain('Son bilgiye göre SMS 246 kişiden 200 kişiye gönderilmişti.')
})

// Covers: FR-SND-09
// Messages wait and none has gone out for a minute: the status says so, in the warning
// tone, counted on the server's clock, so a browser whose clock runs 10 minutes ahead
// does not call a healthy send stalled (the ux-reviewer's U18, the user's decision).
it('SendProgress says when the send has stalled', async () => {
  // The browser is at 07:58:12Z; the server at 07:48:12Z.
  const server = '2026-12-01T07:48:12Z'
  const sending = (lastSent: string) =>
    stats({
      status: 'sending',
      now: server,
      last_sent_at: lastSent,
      channels: [
        channel({ channel: 'sms', frozen: 246, queued: 46, accepted: 200, sms_sent: 200 }),
      ],
    })
  serve(sending('2026-12-01T07:48:00Z'), sending('2026-12-01T07:44:12Z'))
  const wrapper = render()
  await flushPromises()
  expect(wrapper.get('[aria-live="polite"]').text()).toBe('Gönderiliyor')
  expect(wrapper.text()).toContain('son gönderim 12 sn önce')

  await vi.advanceTimersByTimeAsync(2000)
  await flushPromises()
  expect(wrapper.find('.ui-status--warning').text()).toBe('Bekliyor')
  expect(wrapper.text()).toContain('son gönderim 4 dk önce')
  expect(wrapper.text()).toContain(
    'Bir dakikadan uzun süredir mesaj gitmedi. Sırada bekleyen mesajlar kaybolmaz; gönderim kaldığı yerden sürer.',
  )
})
