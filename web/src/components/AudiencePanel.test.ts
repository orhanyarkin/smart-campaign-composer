import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { afterEach, expect, it, vi } from 'vitest'
import type { Campaign, Preview } from '../api/campaigns'
import AudiencePanel from './AudiencePanel.vue'

let mounted: VueWrapper | undefined

const campaign: Campaign = {
  id: 'c1',
  brief: 'brief',
  status: 'audience_ready',
  brief_revision: 1,
  rule: {},
  requested_channels: [],
  content: null,
  audience_stage_seconds: 180,
}

function jsonResponse(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

function render() {
  mounted = mount(AudiencePanel, { props: { campaignId: 'c1', stageSeconds: 180 } })
  return mounted
}

function button(wrapper: VueWrapper, text: string) {
  const found = wrapper.findAll('button').find((b) => b.text() === text)
  if (!found) {
    throw new Error(`no button "${text}" in: ${wrapper.text()}`)
  }
  return found
}

afterEach(() => {
  mounted?.unmount()
  mounted = undefined
  vi.unstubAllGlobals()
  vi.useRealTimers()
})

// Covers: FR-AUD-05
it('AudiencePanel shows unsupported criteria and supported fields', async () => {
  const preview: Preview = {
    campaign: { ...campaign, status: 'draft' },
    attempts: 1,
    blocked: true,
    unsupported_criteria: ['gelir düzeyi', 'cinsiyet'],
    catalog: [
      {
        field: 'city',
        label: 'Şehir',
        ops: ['eq', 'in'],
        description: 'Bir şehir ya da en fazla 20 şehirden biri',
      },
      { field: 'age', label: 'Yaş', ops: ['gte'], description: '18-100 arası' },
    ],
    zone: 'Europe/Istanbul',
  }
  vi.stubGlobal(
    'fetch',
    vi.fn(() => Promise.resolve(jsonResponse(preview))),
  )
  const wrapper = render()
  await button(wrapper, 'Kitleyi çıkar').trigger('click')
  await flushPromises()

  const banner = wrapper.get('[role="alert"]')
  expect(banner.text()).toContain("Brief'in bir kısmı kitle kuralına çevrilemedi")
  expect(banner.findAll('li').map((li) => li.text())).toEqual(['gelir düzeyi', 'cinsiyet'])
  const fields = wrapper.findAll('.audience-catalog dt').map((dt) => dt.text())
  expect(fields).toEqual(['Şehir', 'Yaş'])
  expect(wrapper.text()).toContain('Bir şehir ya da en fazla 20 şehirden biri')
  // No count is shown for a blocked brief.
  expect(wrapper.text()).not.toContain('kişi')
  expect(mounted?.emitted('updated')?.[0]).toEqual([preview.campaign])
  // The one action a blocked brief needs is editing it.
  await button(wrapper, "Brief'i düzenle").trigger('click')
  expect(mounted?.emitted('editBrief')).toHaveLength(1)
})

// Covers: FR-AUD-11
it('AudiencePanel shows elapsed time and cancels the request', async () => {
  vi.useFakeTimers()
  let signal: AbortSignal | undefined
  const fetchMock = vi.fn((_url: string, init?: RequestInit) => {
    signal = init?.signal ?? undefined
    return new Promise<Response>((_resolve, reject) => {
      signal?.addEventListener('abort', () => reject(new DOMException('aborted', 'AbortError')))
    })
  })
  vi.stubGlobal('fetch', fetchMock)
  const wrapper = render()

  await button(wrapper, 'Kitleyi çıkar').trigger('click')
  expect(fetchMock).toHaveBeenCalledWith(
    '/api/campaigns/c1/audience',
    expect.objectContaining({ method: 'POST' }),
  )
  expect(wrapper.text()).toContain('Claude kuralı çıkarıyor')
  expect(wrapper.text()).toContain('0:00 / 3:00')

  await vi.advanceTimersByTimeAsync(72_000)
  expect(wrapper.text()).toContain('1:12 / 3:00')
  // The live region says the state once; the timer, which changes every second, stays
  // out of it, so a screen reader does not read the time every second.
  const live = wrapper.get('[aria-live="polite"]')
  expect(live.text()).toBe('Claude kuralı çıkarıyor.')
  expect(live.text()).not.toContain('/ 3:00')
  expect(wrapper.get('.audience-running').text()).toContain('1:12 / 3:00')

  await button(wrapper, 'İptal').trigger('click')
  await flushPromises()
  expect(signal?.aborted).toBe(true)
  expect(wrapper.text()).toContain('İptal edildi. Kampanya olduğu gibi kaldı.')
  expect(live.text()).toBe('İptal edildi. Kampanya olduğu gibi kaldı.')
  expect(button(wrapper, 'Kitleyi çıkar').exists()).toBe(true)
  expect(mounted?.emitted('updated')).toBeUndefined()
})

// Covers: FR-AUD-11
it('AudiencePanel shows the attempt count as a note', async () => {
  const preview: Preview = {
    campaign,
    attempts: 2,
    blocked: false,
    unsupported_criteria: [],
    description: {
      sentence:
        "İstanbul'daki, son 30 günde en az 1 kez sepetine ürün ekleyen ve son 30 günde alışveriş yapmayan kullanıcılar.",
      conditions: [
        'Şehir: İstanbul',
        'Sepete ekleme: son 30 günde en az 1 kez',
        'Satın alma: son 30 günde hiç yok',
      ],
    },
    counts: { sms: 1246, email: 286 },
    as_of: '2026-11-29T12:00:00+03:00',
    zone: 'Europe/Istanbul',
    windows: [{ days: 30, start: '2026-10-30T12:00:00+03:00', end: '2026-11-29T12:00:00+03:00' }],
  }
  vi.stubGlobal(
    'fetch',
    vi.fn(() => Promise.resolve(jsonResponse(preview))),
  )
  const wrapper = render()
  await button(wrapper, 'Kitleyi çıkar').trigger('click')
  await flushPromises()

  expect(wrapper.text()).toContain('2. denemede doğrulandı.')
  // The sentence leads, then the conditions, then the counts in tr-TR with their condition.
  expect(wrapper.get('.t-lead').text()).toBe(preview.description?.sentence)
  expect(wrapper.findAll('.audience-conditions li').map((li) => li.text())).toEqual(
    preview.description?.conditions,
  )
  const figures = wrapper.findAll('.ui-figure').map((f) => f.text())
  expect(figures[0]).toContain('SMS')
  expect(figures[0]).toContain('1.246')
  expect(figures[0]).toContain('izinli, telefonu kayıtlı')
  expect(figures[1]).toContain('286')
  expect(wrapper.text()).toContain('Onayda yeniden sayılır.')
  expect(wrapper.text()).toContain('(Europe/Istanbul)')
  expect(button(wrapper, 'Kitleyi yeniden çıkar').exists()).toBe(true)
})

// Covers: FR-AUD-11
it('AudiencePanel shows a controlled API error and keeps the campaign draft', async () => {
  vi.stubGlobal(
    'fetch',
    vi.fn(() =>
      Promise.resolve(
        jsonResponse(
          {
            code: 'generation_failed',
            message: 'Claude 3 denemede geçerli bir kural üretemedi.',
            details: { attempts: 3 },
          },
          422,
        ),
      ),
    ),
  )
  const wrapper = render()
  await button(wrapper, 'Kitleyi çıkar').trigger('click')
  await flushPromises()
  expect(wrapper.get('[role="alert"]').text()).toContain(
    'Claude 3 denemede geçerli bir kural üretemedi.',
  )
  expect(button(wrapper, 'Kitleyi yeniden çıkar').exists()).toBe(true)
})

// Covers: FR-AUD-08
it('AudiencePanel shows the stored rule after a reload', async () => {
  const stored: Preview = {
    campaign,
    attempts: 0,
    blocked: false,
    unsupported_criteria: [],
    description: { sentence: "İstanbul'daki kullanıcılar.", conditions: ['Şehir: İstanbul'] },
    counts: { sms: 246, email: 286 },
    as_of: '2026-11-29T12:00:00+03:00',
    zone: 'Europe/Istanbul',
    windows: [],
  }
  const fetchMock = vi.fn(() => Promise.resolve(jsonResponse(stored)))
  vi.stubGlobal('fetch', fetchMock)
  mounted = mount(AudiencePanel, { props: { campaignId: 'c1', stageSeconds: 180, hasRule: true } })
  await flushPromises()

  // It asks for the stored rule, not for a new run, and shows it as the last run did.
  expect(fetchMock).toHaveBeenCalledWith(
    '/api/campaigns/c1/audience',
    expect.objectContaining({ method: 'GET' }),
  )
  expect(mounted.get('.t-lead').text()).toBe("İstanbul'daki kullanıcılar.")
  expect(mounted.text()).toContain('246')
  expect(mounted.text()).toContain('Kayıtlı kural, şimdi yeniden sayıldı.')
  expect(mounted.text()).not.toContain('denemede doğrulandı')
  expect(button(mounted, 'Kitleyi yeniden çıkar').exists()).toBe(true)
})
