import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { afterEach, expect, it, vi } from 'vitest'
import type { ContentCopy, RenderContext } from '../api/campaigns'
import MessageEdit from './MessageEdit.vue'

let mounted: VueWrapper | undefined

const renderContext: RenderContext = {
  longest_name: 'Ayşe',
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

function render(channel: 'sms' | 'email') {
  mounted = mount(MessageEdit, {
    props: { channel, campaignId: 'c1', copy, contentHash: 'h1', renderContext },
    attachTo: document.body,
  })
  return mounted
}

function respond(status: number, body: unknown) {
  const fetchMock = vi.fn<(url: string, init?: RequestInit) => Promise<Response>>(() =>
    Promise.resolve(
      new Response(JSON.stringify(body), {
        status,
        headers: { 'Content-Type': 'application/json' },
      }),
    ),
  )
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

afterEach(() => {
  mounted?.unmount()
  mounted = undefined
  vi.unstubAllGlobals()
})

// Covers: FR-CNT-10, FR-CNT-11
it('MessageEdit shows the SMS cost and the characters that cause it while the marketer types', async () => {
  const wrapper = render('sms')
  const cost = () => wrapper.get('[data-testid="sms-cost"]').text()
  // The generated copy fits one SMS with the longest name and without a name.
  expect(cost()).toContain('En uzun isimle 1 SMS olarak gidecek.')
  // The hint says what the name becomes, also for a recipient without one (D-23).
  expect(wrapper.text()).toContain(
    '{{first_name}} alıcının adıyla değişir. Adı kayıtlı değilse virgülüyle birlikte kalkar.',
  )

  // A circumflex and an emoji are the marketer's to write; the screen says what they cost.
  const emoji = String.fromCodePoint(0x1f600)
  await wrapper
    .get('textarea')
    .setValue(`{{first_name}}, sepetin hâlâ seni bekliyor ${emoji} {{campaign_url}}`)
  expect(cost()).toContain('En uzun isimle 2 SMS olarak gidecek.')
  expect(cost()).toContain(`Metindeki â ve ${emoji} yüzünden her SMS'e daha az karakter sığıyor.`)
  expect(cost()).toContain('Bunlar olmadan 1 SMS olarak giderdi.')
  expect(cost()).toContain('En uzun isimle 107 karakter, sınır 160.')
  // No encoding name or unit reaches the screen.
  for (const word of ['GSM', 'Unicode', 'UCS', 'birim', 'parça']) {
    expect(cost()).not.toContain(word)
  }

  // Over the limit, the length says by how much; the cost never blocks the save.
  await wrapper.get('textarea').setValue(`{{first_name}}, ${'a'.repeat(110)} {{campaign_url}}`)
  expect(wrapper.get('[data-testid="sms-length"]').text()).toBe(
    'En uzun isimle 189 karakter, sınır 160. Metni 29 karakter kısaltın.',
  )
  // Each count stays on one line with its word, and the two sentences may still break
  // apart at "160." (the ux-reviewer's round 2, N1).
  expect(
    wrapper.findAll('[data-testid="sms-length"] .message-edit-keep').map((k) => k.text()),
  ).toEqual(['189 karakter,', '29 karakter'])
  // A text that cannot be saved gets no cost, and "Kaydet" waits for the cut.
  expect(cost()).not.toContain('SMS olarak gidecek')
  const save = wrapper.findAll('button').find((b) => b.text() === 'Kaydet')!
  expect(save.attributes('disabled')).toBeDefined()

  const fetchMock = respond(200, { id: 'c1', content_edited: true })
  await wrapper.get('textarea').setValue(`{{first_name}}, hâlâ ${emoji} {{campaign_url}}`)
  await wrapper.get('form').trigger('submit')
  await flushPromises()
  const [url, init] = fetchMock.mock.calls[0]!
  expect(url).toBe('/api/campaigns/c1/content')
  expect(JSON.parse(String(init?.body))).toEqual({
    base_content_hash: 'h1',
    content: { sms: { body: `{{first_name}}, hâlâ ${emoji} {{campaign_url}}` }, email: copy.email },
  })
  expect(wrapper.emitted('saved')).toHaveLength(1)
})

// Covers: FR-CNT-11
it("MessageEdit shows each problem under its field in the marketer's words", async () => {
  respond(422, {
    code: 'invalid_content',
    message: 'Mesajlar kurallara uymuyor. Hiçbir şey kaydedilmedi.',
    details: {
      errors: [
        { field: 'email.subject', code: 'percent_not_in_brief', message: 'the note for the model' },
        { field: 'email.body', code: 'raw_link', message: 'the note for the model' },
      ],
    },
  })
  const wrapper = render('email')
  await wrapper.get('input').setValue('{{first_name}}, %35 indirim')
  await wrapper.get('form').trigger('submit')
  await flushPromises()

  const fields = wrapper.findAll('.ui-field')
  expect(fields[0]!.get('.ui-field-error').text()).toBe(
    "E-posta konusu brief'te olmayan bir indirim oranı içeriyor.",
  )
  expect(fields[1]!.get('.ui-field-error').text()).toBe(
    'E-posta metni bir bağlantı ya da adres içeriyor. Onun yerine {{campaign_url}} yazın.',
  )
  expect(wrapper.text()).not.toContain('the note for the model')
  expect(wrapper.get('input').attributes('aria-invalid')).toBe('true')
  expect(wrapper.text()).toContain('Değişikliğiniz kaydedilmedi. İşaretli yerleri düzeltin.')
  expect(wrapper.emitted('saved')).toBeUndefined()
})
