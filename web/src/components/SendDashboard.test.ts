import { flushPromises, mount, RouterLinkStub, type VueWrapper } from '@vue/test-utils'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import type { ChannelStats, SendStats } from '../api/campaigns'
import SendDashboard from './SendDashboard.vue'
import { inAnotherZone } from '../composables/zoneTestSupport'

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
    cancelled: 0,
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
    send_at: null,
    cancelled_at: null,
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
/** The count table's rows: each label, its note, and its numbers, a column per channel. */
const rows = (w: VueWrapper) => {
  const notes = new Map(
    w.findAll('tr.ui-count-note').map((n) => [n.attributes('data-note-of'), n.text()]),
  )
  return w.findAll('tr.ui-count-row').map((r) => ({
    label: r.get('.ui-count-label').text(),
    note: notes.get(r.attributes('data-row')) ?? '',
    cells: r.findAll('td.ui-count-number').map((c) => c.text()),
  }))
}
/** One row of the count table, by its label. */
const row = (w: VueWrapper, label: string) => rows(w).find((r) => r.label === label)
/** The table's column heads, the channels in order. */
const heads = (w: VueWrapper) => w.findAll('.ui-count-table thead th').map((h) => h.text())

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
    'SMS 246 kişiye, e-posta 286 kişiye gönderilmek üzere sırada. Henüz hiçbir şey gönderilmedi.',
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
  // The counts, a column per channel: what is still to send includes what is on its way
  // and the retries; more SMS than people says why beside the number (round 1's U2).
  expect(heads(wrapper)).toEqual(['SMS', 'E-posta'])
  expect(rows(wrapper).slice(0, 5)).toEqual([
    { label: 'Onaylanan', note: '', cells: ['246', '286'] },
    { label: 'Gönderildi', note: '', cells: ['200', '112'] },
    {
      label: 'Giden SMS',
      note: 'Bazı alıcıların adındaki harfler yüzünden mesaj birden fazla SMS oldu.',
      cells: ['205', ''],
    },
    { label: 'Gönderilecek', note: '', cells: ['46', '174'] },
    { label: 'Yeniden denenecek', note: '', cells: ['4', '0'] },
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
  // Why there are more SMS than people sits beside the number, not in the note under the
  // result (round 1's U2).
  expect(row(wrapper, 'Giden SMS')?.note).toBe(
    'Bazı alıcıların adındaki harfler yüzünden mesaj birden fazla SMS oldu.',
  )
  expect(wrapper.find('.send-board-state').text()).not.toContain('birden fazla SMS')
  // Nothing is left to retry once completed.
  expect(row(wrapper, 'Yeniden denenecek')).toBeUndefined()
  expect(text).toContain('Gönderilmeyen kişilere yeniden gönderilmez.')
  // A count stays on one line with its word, and "e-posta" whole (U12).
  expect(wrapper.findAll('.send-board-keep').map((k) => k.text())).toContain('251 SMS')
  // "Gönderildi" says what is known, no more; and the flow ends with its next action.
  expect(text).toContain(
    '“Gönderildi”, sağlayıcının mesajı kabul ettiği anlamına gelir. Mesajın alıcıya ulaşıp ulaşmadığı ayrıca bildirilmiyor.',
  )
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
    // Nobody is known to have got it: said first (round 1's U11).
    'E-posta: onaylanan 286 kişiden gönderildiği bilinen kimse yok, 280 kişiye gönderilmedi ve 6 kişinin sonucu bilinmiyor.',
  ])
  // An outcome that stayed unknown may have gone out: its own row, never "gönderilmedi"
  // (FR-SND-06, the user's decision, 2026-12-01).
  expect(row(wrapper, 'Sonucu bilinmiyor')).toEqual({
    label: 'Sonucu bilinmiyor',
    cells: ['0', '6'],
    note: 'Sağlayıcı yanıt vermedi. Mesaj gitmiş olabilir.',
  })
  expect(wrapper.text()).toContain('Gönderilmeyen ya da sonucu bilinmeyen kişilere yeniden')

  // Only unknown outcomes: still one sentence, joined with "ve" (the ux-reviewer's U4).
  await send(
    stats({
      status: 'completed',
      completed_at: '2026-12-01T11:00:03+03:00',
      channels: [channel({ channel: 'email', frozen: 6, accepted: 0, unknown: 6 })],
    }),
  )
  expect(wrapper.findAll('.t-lead').map((l) => l.text())).toEqual([
    'E-posta: onaylanan 6 kişiden gönderildiği bilinen kimse yok ve 6 kişinin sonucu bilinmiyor.',
  ])
})

// Covers: FR-SND-09
it('Dashboard says the send goes on when its state cannot be read', async () => {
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
          throughput: 20,
        }),
      ],
    }),
  )
  expect(wrapper.text()).toContain('SMS 246 kişiden 200 kişiye gönderildi.')
  expect(wrapper.text()).toContain('SMS: saniyede 20 kişiye gönderiliyor (son 10 saniye).')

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
  expect(wrapper.text()).toContain('Gönderim bundan etkilenmez. Durum gelince burada görünür.')
  expect(wrapper.text()).toContain('Son bilgiye göre SMS 246 kişiden 200 kişiye gönderilmişti.')
  // Nothing claims a "now" the page cannot know (round 1's U6).
  expect(wrapper.text()).not.toContain('gönderiliyor (son 10 saniye)')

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
    'Mesaj gitmiyor. Sırada bekleyen mesajlar kaybolmaz ve gönderim kaldığı yerden devam eder.',
  )
})

// Covers: FR-OBS-01
// Each way a message did not go out is a row of its own under "Gönderilmedi", per
// channel, and outcome unknown is never one of them.
it('Dashboard shows failure kinds as separate rows', async () => {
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
  // Every count has its row, at zero too, so the channels line up and nothing jumps
  // (round 1's U4); the kinds come last, under "Gönderilmedi", so a new kind moves no
  // other count.
  expect(rows(wrapper).map((r) => [r.label, ...r.cells])).toEqual([
    ['Onaylanan', '246', '286'],
    ['Gönderildi', '136', '0'],
    ['Giden SMS', '140', ''],
    ['Gönderilecek', '100', '286'],
    ['Yeniden denenecek', '0', '0'],
    ['Sonucu bilinmiyor', '3', '0'],
    ['Gönderilmedi', '7', '0'],
    ['Sağlayıcı kabul etmedi', '4', '0'],
    ['Karakter sınırını aştı', '1', '0'],
    ['İzni geri çekildi', '2', '0'],
  ])
  // The kinds and the details qualify the count above them: quieter rows.
  expect(wrapper.findAll('tr.ui-count-quiet').map((r) => r.get('.ui-count-label').text())).toEqual([
    'Giden SMS',
    'Yeniden denenecek',
    'Sağlayıcı kabul etmedi',
    'Karakter sınırını aştı',
    'İzni geri çekildi',
  ])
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
  expect(banner.text()).toContain('Gönderim servisinden haber alınamıyor.')
  expect(banner.text()).toContain('Sırada bekleyen mesajlar kaybolmaz')
  // The one thing to do (round 1's U3).
  expect(banner.text()).toContain('İki dakika içinde düzelmezse teknik ekibe haber verin.')
  expect(statusWord(wrapper)).toBe('Durdu')
  // How long it has been silent, beside the word, once.
  expect(wrapper.get('.send-board-status').text()).toContain("45 sn'dir")
  expect(wrapper.text()).not.toContain('sinyal')
  // Past two minutes of silence the banner asks outright (round 2's N3).
  await vi.advanceTimersByTimeAsync(80_000)
  expect(wrapper.get('.send-board-status').text()).toContain("2 dk 5 sn'dir")
  expect(wrapper.get('.ui-banner').text()).toContain(
    'kendiliğinden güncellenir. Teknik ekibe haber verin.',
  )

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
  const wrapper = render()
  const waiting = (sms: number, email: number) =>
    stats({
      status: 'approved',
      // Four minutes after the approval.
      now: '2026-12-01T08:02:00Z',
      channels: [
        channel({ channel: 'sms', frozen: 246, queued: 246, sms_sent: 0, ahead: sms }),
        channel({ channel: 'email', frozen: 286, queued: 286, ahead: email }),
      ],
    })
  await send(waiting(1240, 310))
  expect(wrapper.find('.ui-status--info').text()).toBe('Sırada')
  // Said once, with each channel's count (round 1's U8).
  expect(wrapper.text()).toContain(
    'Önce başka kampanyaların mesajları gidecek (SMS 1.240, e-posta 310). Sıra gelince gönderim başlar.',
  )
  expect(wrapper.text().match(/başka kampanyaların/g)).toHaveLength(1)
  expect(wrapper.find('.ui-status--warning').exists()).toBe(false)

  // The email goes out while the SMS waits its turn: the SMS never reads "0 sent"
  // (round 1's U1).
  await send(
    stats({
      status: 'sending',
      last_sent_at: '2026-12-01T10:58:11+03:00',
      channels: [
        channel({ channel: 'sms', frozen: 246, queued: 246, sms_sent: 0, ahead: 520 }),
        channel({ channel: 'email', frozen: 286, queued: 170, accepted: 116, throughput: 12 }),
      ],
    }),
  )
  expect(statusWord(wrapper)).toBe('Gönderiliyor')
  expect(wrapper.text()).toContain(
    'E-posta 286 kişiden 116 kişiye gönderildi. SMS sırada, önce başka kampanyaların 520 mesajı gidecek.',
  )
  expect(wrapper.text()).not.toContain('0 kişiye')

  // The provider refuses the SMS while the email goes out: the word stays
  // "Gönderiliyor", so the SMS part says why (the ux-reviewer's R2).
  await send(
    stats({
      status: 'sending',
      last_sent_at: '2026-12-01T10:58:11+03:00',
      channels: [
        channel({ channel: 'sms', frozen: 246, queued: 230, retrying: 8, failed: 8, sms_sent: 0 }),
        channel({ channel: 'email', frozen: 286, queued: 170, accepted: 116, throughput: 12 }),
      ],
    }),
  )
  expect(statusWord(wrapper)).toBe('Gönderiliyor')
  expect(wrapper.text()).toContain(
    'E-posta 286 kişiden 116 kişiye gönderildi. SMS henüz kimseye gönderilmedi, sağlayıcı şimdiye kadar kabul etmedi ve yeniden deneniyor.',
  )

  // Neither channel sent yet: a sentence each, each with its capital, and no semicolon
  // between them (ui-taste).
  await send(
    stats({
      status: 'sending',
      channels: [
        channel({ channel: 'sms', frozen: 246, queued: 238, retrying: 8, failed: 8, sms_sent: 0 }),
        channel({ channel: 'email', frozen: 286, queued: 280, sending: 6 }),
      ],
    }),
  )
  expect(wrapper.text()).toContain(
    'SMS henüz kimseye gönderilmedi, sağlayıcı şimdiye kadar kabul etmedi ve yeniden deneniyor. E-posta henüz kimseye gönderilmedi.',
  )

  // The SMS sent some, and its rest waits behind another campaign's new messages while
  // the email goes on: its part says so (the slice-reviewer's finding 4).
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
          ahead: 30,
        }),
        channel({ channel: 'email', frozen: 286, queued: 100, accepted: 186, throughput: 12 }),
      ],
    }),
  )
  expect(statusWord(wrapper)).toBe('Gönderiliyor')
  expect(wrapper.text()).toContain(
    'SMS 246 kişiden 200 kişiye, e-posta 286 kişiden 186 kişiye gönderildi. SMS için kalanlar sırada, önce başka kampanyaların 30 mesajı gidecek.',
  )

  await send(waiting(0, 0))
  expect(wrapper.find('.ui-status--warning').text()).toBe('Bekliyor')
  expect(wrapper.text()).toContain(
    'Sırada bekleyen mesajlar kaybolmaz ve gönderim başlayınca gider.',
  )
  expect(wrapper.text()).not.toContain('Gönderim henüz başlamadı.')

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
  expect(wrapper.text()).toContain('Sağlayıcı mesajları kabul etmiyor, gönderim yeniden deneniyor.')

  // A provider that holds every call until it times out keeps messages on their way
  // while nothing goes out: that is a stall, not a send (the slice-reviewer's finding 5).
  await send(
    stats({
      status: 'sending',
      now: '2026-12-01T08:02:00Z',
      last_sent_at: '2026-12-01T10:59:00+03:00',
      channels: [
        channel({
          channel: 'sms',
          frozen: 246,
          queued: 34,
          sending: 12,
          accepted: 200,
          sms_sent: 200,
        }),
      ],
    }),
  )
  expect(wrapper.find('.ui-status--warning').text()).toBe('Bekliyor')
  expect(wrapper.text()).toContain('Mesaj gitmiyor.')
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
  // A pause that lasts is said instead of the speed, never both (round 1's U11).
  expect(text).toContain(
    'SMS: sağlayıcının hız sınırına 3 kez takıldı, şu an kısa bir ara veriliyor.',
  )
  expect(text).toContain('E-posta: son 10 saniyede 6 kişiye gönderildi.')
  expect(statusWord(wrapper)).toBe('Gönderiliyor')
  expect(text).not.toContain('429')

  // Once the pause is over, the speed is said again.
  await vi.advanceTimersByTimeAsync(2000)
  expect(wrapper.text()).toContain(
    'SMS: saniyede 98 kişiye gönderiliyor (son 10 saniye) ve sağlayıcının hız sınırına 3 kez takıldı.',
  )
  expect(wrapper.text()).not.toContain('kısa bir ara veriliyor')

  // A long pause that holds the send: said once, in the sentence, with how long it still
  // lasts, without a subject (round 2's N2).
  await send(
    stats({
      status: 'sending',
      last_sent_at: '2026-12-01T10:57:00+03:00',
      channels: [
        channel({
          channel: 'sms',
          frozen: 246,
          queued: 46,
          accepted: 200,
          sms_sent: 200,
          rate_limited: 21,
          paused_until: '2026-12-01T10:59:44+03:00',
        }),
        channel({ channel: 'email', frozen: 286, accepted: 286 }),
      ],
    }),
  )
  expect(wrapper.find('.ui-status--warning').text()).toBe('Bekliyor')
  expect(wrapper.text()).toContain(
    'Sağlayıcı yavaşlama istedi. SMS gönderimi 1 dk 30 sn sonra devam eder.',
  )
  expect(wrapper.text()).toContain('SMS: sağlayıcının hız sınırına 21 kez takıldı.')
  expect(wrapper.text()).not.toContain('kısa bir ara')

  // Once completed: the 429 answers are counted, never one pause per answer, since the
  // calls in flight can get several for one pause (D-26, the slice-reviewer's finding 3).
  await send(
    stats({
      status: 'completed',
      completed_at: '2026-12-01T10:58:20+03:00',
      channels: [
        channel({ channel: 'sms', frozen: 246, accepted: 246, sms_sent: 246, rate_limited: 1 }),
        channel({ channel: 'email', frozen: 286, accepted: 286, rate_limited: 5 }),
      ],
    }),
  )
  expect(wrapper.text()).toContain(
    'SMS: sağlayıcının hız sınırına bir kez takıldı, kısa bir ara verildi.',
  )
  expect(wrapper.text()).toContain(
    'E-posta: sağlayıcının hız sınırına 5 kez takıldı, kısa aralar verildi.',
  )
  expect(wrapper.text()).not.toContain('her seferinde')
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

// Scheduled send (B-1, D-29). The page's clock is 10:58:12 in Istanbul on 1 December.

/** A scheduled send that has not started: every message queued, due at `sendAt`. */
const waiting = (sendAt: string, worker?: SendStats['worker']) =>
  stats({
    status: 'approved',
    send_at: sendAt,
    channels: [
      channel({ channel: 'sms', frozen: 246, queued: 246, sms_sent: 0 }),
      channel({ channel: 'email', frozen: 286, queued: 286 }),
    ],
    ...(worker ? { worker } : {}),
  })

/** The worker's heartbeat an hour old: it is not running. */
const stale = {
  last_beat_at: '2026-12-01T09:58:12+03:00',
  age_seconds: 3600,
  stale: true,
}

function button(wrapper: VueWrapper, text: string) {
  const found = wrapper.findAll('button').find((b) => b.text() === text)
  if (!found) {
    throw new Error(`no button "${text}" in: ${wrapper.text()}`)
  }
  return found
}

// Covers: B-1
it('SendDashboard shows when a scheduled send starts, in Türkiye time', async () => {
  await inAnotherZone(async () => {
    const wrapper = render()
    await send(waiting('2026-12-03T09:30:00+03:00'))
    expect(statusWord(wrapper)).toBe('Zamanlandı')
    expect(wrapper.text()).toContain('1 gün 22 saat sonra')
    expect(wrapper.text()).toContain(
      "SMS 246 kişiye, e-posta 286 kişiye gönderilmek üzere onaylandı. Gönderim 3 Aralık Perşembe 09:30'da (Türkiye saati) başlayacak.",
    )
    // The audience was frozen at the approval (D-07, D-29).
    expect(wrapper.text()).toContain(
      'Kitle onay anında belirlendi. Sonradan kimse eklenmez ve iznini geri alan kişiye mesaj gitmez.',
    )
    expect(button(wrapper, 'Gönderimi iptal et').exists()).toBe(true)
    expect(wrapper.find('.ui-banner').exists()).toBe(false)
    // Nothing waits in the queue yet: no zone id, no "Sırada".
    expect(wrapper.text()).not.toContain('Europe/Istanbul')
    expect(wrapper.text()).not.toContain('Sırada')
    // What "Gönderildi" means waits until something can be sent (U7).
    expect(wrapper.text()).not.toContain('sağlayıcının mesajı kabul ettiği')

    // The worker stops before the time: the send will be late unless it is back, and the
    // banner says how long it has been silent (U6).
    await send(waiting('2026-12-03T09:30:00+03:00', stale))
    expect(statusWord(wrapper)).toBe('Zamanlandı')
    const banner = wrapper.get('.ui-banner').text()
    expect(banner).toContain('Gönderim servisinden 1 saattir haber alınamıyor.')
    // A condition, not a promise: on time if the service is back by then (N1).
    expect(banner).toContain('Servis gönderim zamanına kadar düzelirse gönderim zamanında başlar.')
  })
})

// Covers: B-1
it('SendDashboard says plainly that a scheduled send is late and why', async () => {
  const wrapper = render()
  await send(waiting('2026-12-01T10:30:00+03:00', stale))
  expect(statusWord(wrapper)).toBe('Gecikti')
  expect(wrapper.text()).toContain('gönderim zamanından bu yana 28 dk')
  expect(wrapper.text()).toContain(
    "Gönderim 1 Aralık Salı 10:30'da (Türkiye saati) başlayacaktı, ama gönderim servisinden haber alınamadığı için henüz hiçbir şey gönderilmedi.",
  )
  expect(wrapper.get('.ui-banner').text()).toContain(
    'Servis yeniden çalışınca gönderim başlar ve bu pano kendiliğinden güncellenir.',
  )
  // Nothing expires by itself: the marketer decides, and the cancel is still open.
  expect(wrapper.text()).toContain('Geç gitmesini istemiyorsanız gönderimi iptal edin.')
  expect(button(wrapper, 'Gönderimi iptal et').exists()).toBe(true)

  // The worker is back and takes the first message: the send runs, and the cancel goes.
  await send(
    stats({
      status: 'sending',
      send_at: '2026-12-01T10:30:00+03:00',
      last_sent_at: '2026-12-01T10:58:11+03:00',
      channels: [
        channel({
          channel: 'sms',
          frozen: 246,
          queued: 236,
          accepted: 10,
          sms_sent: 10,
          throughput: 1,
        }),
        channel({ channel: 'email', frozen: 286, queued: 286 }),
      ],
    }),
  )
  expect(statusWord(wrapper)).toBe('Gönderiliyor')
  expect(wrapper.findAll('button').some((b) => b.text() === 'Gönderimi iptal et')).toBe(false)
})

// Covers: B-1
it('SendDashboard cancels a scheduled send only after a confirmation', async () => {
  const calls: string[] = []
  let answer = () =>
    new Response(JSON.stringify({ id: 'c1', status: 'cancelled' }), {
      status: 200,
      headers: { 'Content-Type': 'application/json' },
    })
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      calls.push(`${init?.method ?? 'GET'} ${url}`)
      return Promise.resolve(answer())
    }),
  )
  const wrapper = render()
  await send(waiting('2026-12-03T09:30:00+03:00'))

  // The first click only asks, and says what a cancel means.
  await button(wrapper, 'Gönderimi iptal et').trigger('click')
  expect(calls).toEqual([])
  const question = wrapper.get('.ui-banner')
  expect(question.text()).toContain('Gönderim iptal edilsin mi?')
  expect(question.text()).toContain(
    'İptal geri alınamaz. Hiçbir mesaj gönderilmez, göndermek isterseniz yeni bir kampanya başlatmanız gerekir.',
  )
  await button(wrapper, 'Vazgeç').trigger('click')
  expect(wrapper.find('.ui-banner').exists()).toBe(false)
  expect(calls).toEqual([])

  // Asked again and confirmed: the cancel goes, and waits for the stream to say so.
  await button(wrapper, 'Gönderimi iptal et').trigger('click')
  await button(wrapper, 'Gönderimi iptal et').trigger('click')
  await flushPromises()
  expect(calls).toEqual(['POST /api/campaigns/c1/cancel'])
  expect(button(wrapper, 'İptal ediliyor…').attributes('disabled')).toBeDefined()
  await send(
    stats({
      status: 'cancelled',
      send_at: '2026-12-03T09:30:00+03:00',
      cancelled_at: '2026-12-01T10:58:13+03:00',
      channels: [
        channel({ channel: 'sms', frozen: 246, cancelled: 246, sms_sent: 0 }),
        channel({ channel: 'email', frozen: 286, cancelled: 286 }),
      ],
    }),
  )
  expect(statusWord(wrapper)).toBe('İptal edildi')
  expect(wrapper.findAll('button')).toHaveLength(0)

  // The worker took the first message meanwhile: the send goes on, said in the info tone.
  answer = () =>
    new Response(
      JSON.stringify({
        code: 'send_started',
        message: 'Gönderim başladığı için artık iptal edilemez.',
        details: {},
      }),
      { status: 409, headers: { 'Content-Type': 'application/json' } },
    )
  wrapper.unmount()
  const again = render()
  await send(waiting('2026-12-03T09:30:00+03:00'))
  await button(again, 'Gönderimi iptal et').trigger('click')
  await button(again, 'Gönderimi iptal et').trigger('click')
  await flushPromises()
  const said = again.get('.ui-banner')
  expect(said.text()).toBe('Gönderim bu sırada başladığı için iptal edilemedi.')
  expect(said.classes()).toContain('ui-banner--info')
  // The refused cancel is gone at once, before the stream says the send started (U2).
  expect(again.findAll('button').some((b) => b.text() === 'Gönderimi iptal et')).toBe(false)
})

// Covers: B-1
it('SendDashboard shows a cancelled send with nothing sent', async () => {
  const wrapper = render()
  await send(
    stats({
      status: 'cancelled',
      send_at: '2026-12-03T09:30:00+03:00',
      cancelled_at: '2026-12-01T10:59:00+03:00',
      channels: [
        channel({ channel: 'sms', frozen: 246, cancelled: 246, sms_sent: 0 }),
        channel({ channel: 'email', frozen: 286, cancelled: 286 }),
      ],
    }),
  )
  expect(statusWord(wrapper)).toBe('İptal edildi')
  expect(wrapper.text()).toContain('1 Aralık 2026 10:59')
  expect(wrapper.text()).toContain('Gönderim başlamadan iptal edildi. Hiçbir mesaj gönderilmedi.')
  expect(wrapper.text()).toContain('Bu kampanya yeniden onaylanamaz.')
  expect(row(wrapper, 'Gönderildi')?.cells).toEqual(['0', '0'])
  expect(row(wrapper, 'Gönderilmedi')?.cells).toEqual(['246', '286'])
  expect(row(wrapper, 'İptal edildi')?.cells).toEqual(['246', '286'])
  expect(wrapper.findAll('button')).toHaveLength(0)
  expect(wrapper.getComponent(RouterLinkStub).text()).toBe('Yeni kampanya başlat')
  // The last state: the page closed the stream.
  expect(stream().readyState).toBe(FakeEventSource.CLOSED)
})
