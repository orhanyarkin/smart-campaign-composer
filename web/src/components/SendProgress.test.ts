import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import type { ChannelStats, SendStats } from '../api/campaigns'
import SendProgress from './SendProgress.vue'

let mounted: VueWrapper | undefined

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
    ...c,
  }
}

/** Stubs fetch so that each stats request gets the next answer, the last one again. */
function serve(...answers: SendStats[]) {
  let n = 0
  const fetchMock = vi.fn((url: string) => {
    expect(url).toBe('/api/campaigns/c1/stats')
    const body = answers[Math.min(n, answers.length - 1)]
    n++
    return Promise.resolve(
      new Response(JSON.stringify(body), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      }),
    )
  })
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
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
    {
      status: 'approved',
      channels: [channel({ channel: 'sms', frozen: 246, queued: 246, sms_sent: 0 })],
    },
    {
      status: 'sending',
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
    },
  )
  mounted = mount(SendProgress, { props: { campaignId: 'c1' } })
  await flushPromises()
  // Before the worker reaches it, nothing has gone out yet, and it says so.
  expect(mounted.text()).toContain('Mesajlar gönderim için sırada; henüz hiçbir şey gönderilmedi.')

  await vi.advanceTimersByTimeAsync(2000)
  await flushPromises()
  expect(fetchMock).toHaveBeenCalledTimes(2)
  expect(mounted.text()).toContain('Gönderiliyor')
  // One line: the messages as a whole, never every state.
  expect(mounted.text()).toContain(
    '532 mesajdan 312 tanesi gönderildi; 4 tanesi yeniden denenecek.',
  )
  expect(mounted.find('dl').exists()).toBe(false)
  // The status word is announced; the count, which changes every 2 s, is not.
  const live = mounted.get('[aria-live="polite"]')
  expect(live.text()).toBe('Gönderiliyor')

  // It keeps asking while the campaign sends.
  await vi.advanceTimersByTimeAsync(2000)
  expect(fetchMock).toHaveBeenCalledTimes(3)
})

// Covers: FR-SND-09
it('SendProgress shows the outcome per channel and the SMS that went out', async () => {
  const fetchMock = serve({
    status: 'completed',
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
  })
  mounted = mount(SendProgress, { props: { campaignId: 'c1' } })
  await flushPromises()
  const text = mounted.text()
  expect(text).toContain('Tamamlandı')
  // How many SMS went out, counted per message as sent, beside the people.
  expect(text).toContain('240 kişiye 251 SMS ve 286 kişiye e-posta gönderildi.')
  // Each way a message did not go out, apart, with its reason; the email had none.
  const rows = mounted.findAll('.ui-figure').map((r) => r.text())
  expect(rows).toHaveLength(3)
  expect(rows[0]).toContain('SMS gönderilemedi')
  expect(rows[0]).toContain('3')
  expect(rows[1]).toContain('SMS sınırı aştı')
  expect(rows[1]).toContain('kesilip gönderilmedi')
  expect(rows[2]).toContain('SMS izni geri çekildi')
  expect(text).not.toContain('E-posta gönderilemedi')
  // "Gönderildi" says what is known, no more.
  expect(text).toContain('alıcıya ulaşıp ulaşmadığı ayrıca bildirilmiyor.')

  // A completed send is not asked for again.
  await vi.advanceTimersByTimeAsync(10_000)
  expect(fetchMock).toHaveBeenCalledTimes(1)
})
