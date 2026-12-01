import { flushPromises, mount, RouterLinkStub, type VueWrapper } from '@vue/test-utils'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import type { ChannelStats, SendStats } from '../api/campaigns'
import SendDashboard from './SendDashboard.vue'

let mounted: VueWrapper | undefined

const APPROVED = '2026-12-01T10:58:00+03:00'

/**
 * The browser's EventSource as far as the dashboard uses it (jsdom has none): the test
 * sends each state, breaks the stream, and sees whether the page closed it.
 */
class FakeEventSource {
  static readonly CONNECTING = 0
  static readonly OPEN = 1
  static readonly CLOSED = 2
  static all: FakeEventSource[] = []

  readyState = FakeEventSource.CONNECTING
  private readonly listeners = new Map<string, ((event: Event) => void)[]>()

  constructor(readonly url: string) {
    FakeEventSource.all.push(this)
  }

  addEventListener(type: string, listener: (event: Event) => void) {
    this.listeners.set(type, [...(this.listeners.get(type) ?? []), listener])
  }

  close() {
    this.readyState = FakeEventSource.CLOSED
  }

  /** The server sends a state. */
  send(stats: SendStats) {
    this.readyState = FakeEventSource.OPEN
    const event = new MessageEvent('stats', { data: JSON.stringify(stats) })
    for (const listener of this.listeners.get('stats') ?? []) {
      listener(event)
    }
  }

  /** The stream breaks; the browser tries again unless `gaveUp` (an error answer). */
  fail(gaveUp = false) {
    this.readyState = gaveUp ? FakeEventSource.CLOSED : FakeEventSource.CONNECTING
    for (const listener of this.listeners.get('error') ?? []) {
      listener(new Event('error'))
    }
  }
}

/** The last stream the page opened. */
function stream(): FakeEventSource {
  const s = FakeEventSource.all.at(-1)
  if (!s) {
    throw new Error('no stream was opened')
  }
  return s
}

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
    throughput: 0,
    rate_limited: 0,
    paused_until: null,
    ahead: 0,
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
    worker: { last_beat_at: new Date().toISOString(), age_seconds: 1, stale: false },
    ...s,
  }
}

async function send(s: SendStats) {
  stream().send(s)
  await flushPromises()
}

function render(channels: ('sms' | 'email')[] = ['sms', 'email']) {
  mounted = mount(SendDashboard, {
    props: { campaignId: 'c1', frozen: { sms: 246, email: 286 }, channels },
    global: { stubs: { RouterLink: RouterLinkStub } },
  })
  return mounted
}

/** The status word, which is announced as it changes. */
const statusWord = (w: VueWrapper) => w.get('.send-board-status [aria-live="polite"]').text()
/** The rows of a channel's counts, as text. */
const rows = (w: VueWrapper, name: string) =>
  w
    .findAll('.send-board-channel')
    .find((s) => s.get('h2').text() === name)
    ?.findAll('.ui-figure')
    .map((r) => {
      const note = r.find('.ui-figure-name .t-sm')
      return {
        label: r.get('.ui-figure-label').text(),
        value: r.get('.ui-figure-number').text(),
        note: note.exists() ? note.text() : '',
      }
    }) ?? []

beforeEach(() => {
  FakeEventSource.all = []
  vi.stubGlobal('EventSource', FakeEventSource)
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
it('Dashboard shows one line of progress while the campaign sends', async () => {
  const wrapper = render()
  expect(stream().url).toBe('/api/campaigns/c1/events')
  await send(
    stats({
      status: 'approved',
      channels: [
        channel({ channel: 'sms', frozen: 246, queued: 246, sms_sent: 0 }),
        channel({ channel: 'email', frozen: 286, queued: 286 }),
      ],
    }),
  )
  // Before the worker reaches it: a status, how long it has waited, and that nothing went.
  expect(statusWord(wrapper)).toBe('Sırada')
  expect(wrapper.text()).toContain('onaydan bu yana 12 sn')
  expect(wrapper.text()).toContain(
    'SMS 246 kişiye, e-posta 286 kişiye gönderilmek üzere sırada; henüz hiçbir şey gönderilmedi.',
  )

  await send(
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
          throughput: 40,
        }),
        channel({ channel: 'email', frozen: 286, queued: 174, accepted: 112, throughput: 11.2 }),
      ],
    }),
  )
  // One line, per channel, in people; the time is the last message's, so a stall shows.
  expect(statusWord(wrapper)).toBe('Gönderiliyor')
  expect(wrapper.text()).toContain('son gönderim az önce')
  expect(wrapper.text()).toContain(
    'SMS 246 kişiden 200 kişiye, e-posta 286 kişiden 112 kişiye gönderildi.',
  )
  expect(wrapper.text()).toContain('“Gönderildi”, sağlayıcının mesajı kabul ettiği anlamına gelir')
  // The counts per channel: what waits includes what is on its way and the retries.
  expect(rows(wrapper, 'SMS').slice(0, 2)).toEqual([
    { label: 'Gönderildi', value: '200', note: '205 SMS gitti.' },
    { label: 'Bekliyor', value: '46', note: '4 kişiye yeniden denenecek.' },
  ])
})

// Covers: FR-SND-09
it('Dashboard shows the outcome per channel and the SMS that went out', async () => {
  const wrapper = render()
  await send(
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
  const text = wrapper.text()
  expect(statusWord(wrapper)).toBe('Tamamlandı')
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
  expect(text).toContain('Gönderilmeyen kişilere yeniden gönderilmez.')
  // A count stays on one line with its word, and "e-posta" whole (U12).
  expect(wrapper.findAll('.send-board-keep').map((k) => k.text())).toContain('251 SMS')
  // "Gönderildi" says what is known, no more; and the flow ends with its next action.
  expect(text).toContain('alıcıya ulaşıp ulaşmadığı ayrıca bildirilmiyor.')
  const next = wrapper.getComponent(RouterLinkStub)
  expect(next.props('to')).toBe('/')
  expect(next.text()).toBe('Yeni kampanya başlat')
})

// Covers: FR-SND-09
// A send that ended with most of a channel not sent is not shown as a plain success
// (the ux-reviewer's U11): the same word, in the warning tone, not red.
it('Dashboard warns when most of a channel did not go out', async () => {
  const wrapper = render()
  await send(
    stats({
      status: 'completed',
      completed_at: '2026-12-01T11:00:03+03:00',
      channels: [
        channel({ channel: 'sms', frozen: 246, accepted: 12, failed: 234, sms_sent: 12 }),
        channel({ channel: 'email', frozen: 286, accepted: 0, failed: 280, unknown: 6 }),
      ],
    }),
  )
  expect(wrapper.find('.ui-status--warning').text()).toBe('Tamamlandı')
  expect(wrapper.find('.ui-status--danger').exists()).toBe(false)
  expect(wrapper.findAll('.t-lead').map((l) => l.text())).toEqual([
    'SMS: onaylanan 246 kişiden 12 kişiye 12 SMS gönderildi, 234 kişiye gönderilmedi.',
    'E-posta: onaylanan 286 kişiden 280 kişiye gönderilmedi, 6 kişinin sonucu bilinmiyor.',
  ])
  // An outcome that stayed unknown may have gone out: its own row, never "gönderilmedi"
  // (FR-SND-06, the user's decision, 2026-12-01).
  expect(rows(wrapper, 'E-posta').find((r) => r.label === 'Sonucu bilinmiyor')).toEqual({
    label: 'Sonucu bilinmiyor',
    value: '6',
    note: 'Sağlayıcı yanıt vermedi; mesaj gitmiş olabilir.',
  })
  expect(wrapper.text()).toContain('Gönderilmeyen ya da sonucu bilinmeyen kişilere yeniden')
})

// Covers: FR-SND-09
it('Dashboard says the send goes on when its state cannot be read', async () => {
  const wrapper = render()
  await send(
    stats({
      status: 'sending',
      last_sent_at: '2026-12-01T10:58:11+03:00',
      channels: [
        channel({ channel: 'sms', frozen: 246, queued: 46, accepted: 200, sms_sent: 200 }),
      ],
    }),
  )
  expect(wrapper.text()).toContain('SMS 246 kişiden 200 kişiye gönderildi.')

  // A short break is not shown: the browser connects again by itself.
  stream().fail()
  await vi.advanceTimersByTimeAsync(2000)
  expect(statusWord(wrapper)).toBe('Gönderiliyor')

  // The api answers with an error: the browser gives up, the page opens a new stream.
  stream().fail(true)
  await vi.advanceTimersByTimeAsync(6000)
  await flushPromises()
  expect(FakeEventSource.all.length).toBeGreaterThan(1)
  // What it means for the send comes first; the last numbers stay, marked as last known,
  // with how old they are (U4, U13).
  expect(statusWord(wrapper)).toBe('Durum alınamıyor')
  expect(wrapper.text()).toContain('son bilgi 8 sn önce')
  expect(wrapper.text()).toContain('Gönderim bundan etkilenmez; durum gelince burada görünür.')
  expect(wrapper.text()).toContain('Son bilgiye göre SMS 246 kişiden 200 kişiye gönderilmişti.')

  // The new stream brings the state back.
  await send(
    stats({
      status: 'sending',
      last_sent_at: '2026-12-01T10:58:20+03:00',
      channels: [channel({ channel: 'sms', frozen: 246, queued: 6, accepted: 240, sms_sent: 240 })],
    }),
  )
  expect(statusWord(wrapper)).toBe('Gönderiliyor')
})

// Covers: FR-SND-09
// Messages wait and none has gone out for a minute: the status says so, in the warning
// tone, counted on the server's clock, so a browser whose clock runs 10 minutes ahead
// does not call a healthy send stalled (the ux-reviewer's U18, the user's decision).
it('Dashboard says when the send has stalled', async () => {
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
  const wrapper = render()
  await send(sending('2026-12-01T07:48:00Z'))
  expect(statusWord(wrapper)).toBe('Gönderiliyor')
  expect(wrapper.text()).toContain('son gönderim 12 sn önce')

  await send(sending('2026-12-01T07:44:12Z'))
  expect(wrapper.find('.ui-status--warning').text()).toBe('Bekliyor')
  expect(wrapper.text()).toContain('son gönderim 4 dk önce')
  expect(wrapper.text()).toContain(
    'Mesaj gitmiyor. Sırada bekleyen mesajlar kaybolmaz; gönderim kaldığı yerden sürer.',
  )
})

// Covers: FR-OBS-01
// Each way a message did not go out is a row of its own under "Gönderilmedi", per
// channel, and outcome unknown is never one of them.
it('Dashboard shows failure kinds as separate tiles', async () => {
  const wrapper = render()
  await send(
    stats({
      status: 'sending',
      last_sent_at: '2026-12-01T10:58:11+03:00',
      channels: [
        channel({
          channel: 'sms',
          frozen: 246,
          queued: 100,
          accepted: 136,
          failed: 4,
          failed_validation: 1,
          skipped_no_consent: 2,
          unknown: 3,
          sms_sent: 140,
        }),
        channel({ channel: 'email', frozen: 286, queued: 286 }),
      ],
    }),
  )
  expect(rows(wrapper, 'SMS').map((r) => [r.label, r.value])).toEqual([
    ['Gönderildi', '136'],
    ['Bekliyor', '100'],
    ['Gönderilmedi', '7'],
    ['Sağlayıcı kabul etmedi', '4'],
    ['Karakter sınırını aştı', '1'],
    ['İzni geri çekildi', '2'],
    ['Sonucu bilinmiyor', '3'],
  ])
  // The kinds qualify the count above them: quieter rows.
  expect(wrapper.findAll('.ui-figure--quiet')).toHaveLength(3)
  // A channel with nothing not sent has no kind rows, and still its four counts.
  expect(rows(wrapper, 'E-posta')).toHaveLength(4)
  expect(wrapper.text()).toContain('onaylanan 246 kişi')
})

// Covers: FR-OBS-01
// The page follows the stream, and closes it once the campaign completed, so the browser
// does not connect again (A-22).
it('Dashboard follows the event stream and closes it once completed', async () => {
  const wrapper = render(['email'])
  const s = stream()
  for (const accepted of [10, 120, 280]) {
    await send(
      stats({
        status: 'sending',
        last_sent_at: '2026-12-01T10:58:11+03:00',
        channels: [
          channel({
            channel: 'email',
            frozen: 286,
            queued: 286 - accepted,
            accepted,
            throughput: 30,
          }),
        ],
      }),
    )
    expect(wrapper.text()).toContain(`E-posta 286 kişiden ${accepted} kişiye gönderildi.`)
  }
  expect(s.readyState).toBe(FakeEventSource.OPEN)
  await send(
    stats({
      status: 'completed',
      completed_at: '2026-12-01T10:58:20+03:00',
      channels: [channel({ channel: 'email', frozen: 286, accepted: 286 })],
    }),
  )
  expect(statusWord(wrapper)).toBe('Tamamlandı')
  expect(s.readyState).toBe(FakeEventSource.CLOSED)
  // The end of the stream is no error, and nothing opens it again.
  s.fail(true)
  await vi.advanceTimersByTimeAsync(10_000)
  expect(FakeEventSource.all).toHaveLength(1)
  expect(statusWord(wrapper)).toBe('Tamamlandı')
  expect(wrapper.emitted('status')?.map((e) => e[0])).toEqual(['sending', 'completed'])
})

// Covers: FR-OBS-01
// A worker that stopped signalling is said at the top, with that the waiting messages
// are not lost; the word is "Durdu", not a stall of this campaign (A-23, D-26).
it('Dashboard shows a banner when the worker heartbeat is stale', async () => {
  const wrapper = render(['sms'])
  await send(
    stats({
      status: 'sending',
      last_sent_at: '2026-12-01T10:57:00+03:00',
      worker: { last_beat_at: '2026-12-01T10:57:27+03:00', age_seconds: 45, stale: true },
      channels: [
        channel({ channel: 'sms', frozen: 246, queued: 46, accepted: 200, sms_sent: 200 }),
      ],
    }),
  )
  const banner = wrapper.get('.ui-banner--warning')
  expect(banner.attributes('role')).toBe('alert')
  expect(banner.text()).toContain('Gönderim servisi yanıt vermiyor; son sinyali 45 sn önce geldi.')
  expect(banner.text()).toContain('Sırada bekleyen mesajlar kaybolmaz')
  expect(statusWord(wrapper)).toBe('Durdu')

  await send(
    stats({
      status: 'sending',
      last_sent_at: '2026-12-01T10:58:11+03:00',
      channels: [
        channel({
          channel: 'sms',
          frozen: 246,
          queued: 6,
          accepted: 240,
          sms_sent: 240,
          throughput: 40,
        }),
      ],
    }),
  )
  expect(wrapper.find('.ui-banner').exists()).toBe(false)
  expect(statusWord(wrapper)).toBe('Gönderiliyor')
})

// Covers: FR-OBS-01
// Behind other campaigns, a campaign waits its turn: "Sırada" in the info tone, however
// long it waits; with nothing ahead and nothing going out for a minute, it has stalled
// (D-26).
it('Dashboard tells a campaign queued behind others from a stalled send', async () => {
  const wrapper = render(['sms'])
  const waiting = (ahead: number) =>
    stats({
      status: 'approved',
      // Four minutes after the approval.
      now: '2026-12-01T08:02:00Z',
      channels: [channel({ channel: 'sms', frozen: 246, queued: 246, sms_sent: 0, ahead })],
    })
  await send(waiting(1240))
  expect(wrapper.find('.ui-status--info').text()).toBe('Sırada')
  expect(wrapper.text()).toContain(
    'Önce başka kampanyaların mesajları gidiyor; sıra gelince gönderim başlar.',
  )
  expect(wrapper.text()).toContain('Önce başka kampanyaların 1.240 mesajı gidecek.')
  expect(wrapper.find('.ui-status--warning').exists()).toBe(false)

  await send(waiting(0))
  expect(wrapper.find('.ui-status--warning').text()).toBe('Bekliyor')
  expect(wrapper.text()).toContain('Gönderim henüz başlamadı.')

  // Stalled while the provider refuses: the cause the numbers show.
  await send(
    stats({
      status: 'sending',
      now: '2026-12-01T08:02:00Z',
      last_sent_at: '2026-12-01T10:59:00+03:00',
      channels: [
        channel({
          channel: 'sms',
          frozen: 246,
          queued: 40,
          retrying: 6,
          accepted: 200,
          sms_sent: 200,
        }),
      ],
    }),
  )
  expect(wrapper.find('.ui-status--warning').text()).toBe('Bekliyor')
  expect(wrapper.text()).toContain('Sağlayıcı mesajları kabul etmiyor; yeniden deneniyor.')
})

// Covers: FR-OBS-01
// Per channel, quieter: the throughput, the provider's rate limit and a pause that lasts;
// a pause never changes the status word.
it('Dashboard shows the throughput, the 429s and a pause per channel', async () => {
  const wrapper = render()
  await send(
    stats({
      status: 'sending',
      last_sent_at: '2026-12-01T10:58:11+03:00',
      channels: [
        channel({
          channel: 'sms',
          frozen: 246,
          queued: 46,
          accepted: 200,
          sms_sent: 200,
          throughput: 97.6,
          rate_limited: 3,
          paused_until: '2026-12-01T10:58:13+03:00',
        }),
        channel({ channel: 'email', frozen: 286, queued: 280, accepted: 6, throughput: 0.6 }),
      ],
    }),
  )
  const text = wrapper.text()
  expect(text).toContain('Saniyede 98 mesaj gidiyor (son 10 saniye).')
  expect(text).toContain('Sağlayıcının hız sınırına 3 kez takıldı.')
  expect(text).toContain('Şu an kısa bir ara veriliyor.')
  expect(text).toContain('Son 10 saniyede 6 mesaj gitti.')
  expect(statusWord(wrapper)).toBe('Gönderiliyor')
  expect(text).not.toContain('429')

  // Once the pause is over, it is not said.
  await vi.advanceTimersByTimeAsync(2000)
  expect(wrapper.text()).not.toContain('Şu an kısa bir ara veriliyor.')
})

// Covers: NFR-A11Y-01
// The status word is announced when it changes; the totals, which change every second,
// at most every 5 s.
it('Dashboard announces totals through a throttled live region', async () => {
  const wrapper = render(['sms'])
  const totals = () => wrapper.get('.visually-hidden[aria-live="polite"]').text()
  const sending = (accepted: number) =>
    stats({
      status: 'sending',
      last_sent_at: '2026-12-01T10:58:11+03:00',
      channels: [
        channel({
          channel: 'sms',
          frozen: 246,
          queued: 246 - accepted,
          accepted,
          sms_sent: accepted,
          throughput: 50,
        }),
      ],
    })
  await send(sending(10))
  await vi.advanceTimersByTimeAsync(0)
  expect(totals()).toBe('SMS 246 kişiden 10 kişiye gönderildi.')

  for (const accepted of [60, 110, 160]) {
    await vi.advanceTimersByTimeAsync(1000)
    await send(sending(accepted))
  }
  // Three changes within 5 s: nothing announced yet.
  expect(totals()).toBe('SMS 246 kişiden 10 kişiye gönderildi.')
  await vi.advanceTimersByTimeAsync(2000)
  expect(totals()).toBe('SMS 246 kişiden 160 kişiye gönderildi.')
  expect(statusWord(wrapper)).toBe('Gönderiliyor')
})
