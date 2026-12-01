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
  content_edited: false,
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
  expect(banner.text()).toContain("Brief'in bir kısmı kitleye çevrilemedi.")
  expect(banner.findAll('li').map((li) => li.text())).toEqual(['Gelir düzeyi', 'Cinsiyet'])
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
  expect(wrapper.text()).toContain('Kitle çıkarılıyor')
  // The elapsed time and the limit in words, not as a clock (ui-taste).
  expect(wrapper.get('.audience-running').text()).toContain('0 sn · en fazla 3 dakika')

  await vi.advanceTimersByTimeAsync(72_000)
  // The live region says the state once; the timer, which changes every second, stays
  // out of it, so a screen reader does not read the time every second.
  const live = wrapper.get('[aria-live="polite"]')
  expect(live.text()).toBe('Kitle çıkarılıyor.')
  expect(live.text()).not.toContain('sn')
  expect(wrapper.get('.audience-running').text()).toContain('1 dk 12 sn · en fazla 3 dakika')

  await button(wrapper, 'İptal').trigger('click')
  await flushPromises()
  expect(signal?.aborted).toBe(true)
  expect(wrapper.text()).toContain('Durduruldu. Kampanya olduğu gibi kaldı.')
  expect(live.text()).toBe('Durduruldu. Kampanya olduğu gibi kaldı.')
  expect(button(wrapper, 'Kitleyi çıkar').exists()).toBe(true)
  expect(mounted?.emitted('updated')).toBeUndefined()
})

// Covers: FR-AUD-11
it('AudiencePanel shows the attempt count under its details', async () => {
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

  // The attempt and the time window are kept, as secondary information (ui-taste).
  const details = wrapper.get('details')
  expect(details.attributes('open')).toBeUndefined()
  expect(details.get('summary').text()).toBe('Ayrıntılar')
  expect(details.text()).toContain('Kural 2. denemede kontrolden geçti.')
  expect(details.text()).toContain('Son 30 gün: 30 Ekim 2026 12:00 ile 29 Kasım 2026 12:00 arası.')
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
  expect(wrapper.text()).toContain(
    '29 Kasım 2026 12:00 itibarıyla sayıldı. Onayda yeniden sayılır.',
  )
  // A time zone id is ours, not the marketer's.
  expect(wrapper.text()).not.toContain('Europe/Istanbul')
  // The primary action first, in one row with the secondary.
  expect(wrapper.findAll('.audience-actions button').map((b) => b.text())).toEqual([
    'Mesajlara geç',
    'Kitleyi yeniden çıkar',
  ])
  await button(wrapper, 'Mesajlara geç').trigger('click')
  expect(mounted?.emitted('next')).toHaveLength(1)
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
            message: '3 denemede kurallara uyan bir kitle çıkarılamadı.',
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
    '3 denemede kurallara uyan bir kitle çıkarılamadı.',
  )
  expect(button(wrapper, 'Kitleyi yeniden çıkar').exists()).toBe(true)
})

// Covers: FR-AUD-11, NFR-REL-05
it('AudiencePanel says a rejected request is a setting to fix, not a retry', async () => {
  vi.stubGlobal(
    'fetch',
    vi.fn(() =>
      Promise.resolve(
        jsonResponse(
          {
            code: 'llm_rejected',
            message:
              'Yapay zekâ hizmeti isteği reddetti. Bu bir ayar sorunu, yeniden denemek işe yaramaz. Teknik ekibe haber verin.',
            details: { attempts: 1 },
          },
          502,
        ),
      ),
    ),
  )
  const wrapper = render()
  await button(wrapper, 'Kitleyi çıkar').trigger('click')
  await flushPromises()
  const alert = wrapper.get('[role="alert"]').text()
  expect(alert).toContain('Yapay zekâ hizmeti isteği reddetti.')
  expect(alert).toContain(
    'Bu bir ayar sorunu, yeniden denemek işe yaramaz. Teknik ekibe haber verin.',
  )
  expect(alert).not.toContain('Yeniden deneyebilirsiniz')
  // The retry stays for after the fix, but it is not the primary action.
  expect(button(wrapper, 'Kitleyi yeniden çıkar').classes()).not.toContain('ui-button--primary')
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
  mounted = mount(AudiencePanel, {
    props: { campaignId: 'c1', stageSeconds: 180, hasRule: true, hasContent: true },
  })
  await flushPromises()

  // It asks for the stored rule, not for a new run, and shows it as the last run did.
  expect(fetchMock).toHaveBeenCalledWith(
    '/api/campaigns/c1/audience',
    expect.objectContaining({ method: 'GET' }),
  )
  expect(mounted.get('.t-lead').text()).toBe("İstanbul'daki kullanıcılar.")
  expect(mounted.text()).toContain('246')
  expect(mounted.text()).toContain('Kayıtlı kural, şimdi yeniden sayıldı.')
  expect(mounted.text()).not.toContain('denemede kontrolden geçti')
  expect(button(mounted, 'Kitleyi yeniden çıkar').exists()).toBe(true)
  // A new audience clears the saved messages, and the screen says so before the click.
  expect(mounted.get('.audience-warning').text()).toBe(
    'Kitleyi yeniden çıkarırsanız kayıtlı mesajlar silinir.',
  )
})
