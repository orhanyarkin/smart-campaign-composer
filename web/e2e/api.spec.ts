import { expect, test } from '@playwright/test'

// The CASE sample brief, as the browser test sends it.
const SAMPLE_BRIEF =
  "Son 30 günde sepetine ürün ekleyip alışveriş yapmayan İstanbul'daki kullanıcılara %30 indirim hatırlatması gönder. Samimi ama kısa olsun."

interface ChannelStats {
  channel: 'sms' | 'email'
  frozen: number
  queued: number
  retrying: number
  sending: number
  accepted: number
  failed: number
  failed_validation: number
  skipped_no_consent: number
  unknown: number
}

interface SendStats {
  status: string
  channels: ChannelStats[]
  worker: { stale: boolean }
}

/** The `stats` events of a dashboard stream, in order. */
function statsEvents(body: string): SendStats[] {
  return body
    .split('\n\n')
    .filter((block) => block.startsWith('event: stats\n'))
    .map((block) => JSON.parse(block.slice(block.indexOf('data: ') + 6)) as SendStats)
}

// The smoke run's API happy path (TOOL-05): the API alone, through nginx, from a brief
// to a completed send, with no browser. It reads both event streams as a client does:
// the copy's, and the dashboard's, which ends after the completed state (FR-OBS-01).
// Covers: TOOL-05, FR-OBS-01
test('API runs sample brief to completed send through nginx', async ({ request }) => {
  // The send of 532 messages with the mock's default failures takes about 10 s on an
  // empty queue; a stack used before may hold other campaigns' messages, which go first.
  test.setTimeout(120_000)
  const created = await request.post('/api/campaigns', {
    data: { brief: SAMPLE_BRIEF },
    headers: { 'Idempotency-Key': `api-${crypto.randomUUID()}` },
  })
  expect(created.status()).toBe(201)
  const { id } = (await created.json()) as { id: string }

  const audience = await request.post(`/api/campaigns/${id}/audience`)
  expect(audience.status()).toBe(200)
  const { counts } = (await audience.json()) as { counts: { sms: number; email: number } }
  expect(counts).toEqual({ sms: 246, email: 286 })

  const generation = await request.post(`/api/campaigns/${id}/content/generate`)
  expect(generation.headers()['content-type']).toBe('text/event-stream')
  expect(await generation.text()).toContain('event: validated')

  const campaign = (await (await request.get(`/api/campaigns/${id}`)).json()) as {
    status: string
    content_hash: string
  }
  expect(campaign.status).toBe('content_ready')
  const approved = await request.post(`/api/campaigns/${id}/approve`, {
    data: {
      content_hash: campaign.content_hash,
      channels: ['sms', 'email'],
      preview_counts: counts,
    },
  })
  expect(approved.status()).toBe(200)

  // The dashboard's stream: the state on connect, each change, and the end after the
  // completed state, so the whole body arrives once the send is done.
  const stream = await request.get(`/api/campaigns/${id}/events`, { timeout: 100_000 })
  expect(stream.headers()['content-type']).toBe('text/event-stream')
  const events = statsEvents(await stream.text())
  expect(events.length).toBeGreaterThan(1)
  const last = events.at(-1)!
  expect(last.status).toBe('completed')
  expect(last.worker.stale).toBe(false)
  for (const c of last.channels) {
    expect(c.queued + c.retrying + c.sending, c.channel).toBe(0)
    expect(c.accepted + c.failed + c.failed_validation + c.skipped_no_consent + c.unknown).toBe(
      c.frozen,
    )
  }
  expect(last.channels.map((c) => [c.channel, c.frozen])).toEqual([
    ['sms', 246],
    ['email', 286],
  ])

  // GET .../stats gives the same counts once (the throughput, a window of the last 10 s,
  // keeps sliding after the end).
  const stats = (await (await request.get(`/api/campaigns/${id}/stats`)).json()) as SendStats
  const ends = (s: SendStats) =>
    s.channels.map((c) => [
      c.channel,
      c.accepted,
      c.failed,
      c.failed_validation,
      c.skipped_no_consent,
      c.unknown,
    ])
  expect(stats.status).toBe('completed')
  expect(ends(stats)).toEqual(ends(last))
})
