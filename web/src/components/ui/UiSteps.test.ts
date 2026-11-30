import { mount } from '@vue/test-utils'
import { expect, it } from 'vitest'
import { createMemoryHistory, createRouter } from 'vue-router'
import UiSteps, { type Step } from './UiSteps.vue'

const steps: Step[] = [
  { name: 'Brief', state: 'done', to: '/brief' },
  { name: 'Kitle', state: 'current' },
  { name: 'Mesajlar', state: 'upcoming' },
  { name: 'Onay', state: 'upcoming' },
  { name: 'Gönderim', state: 'upcoming' },
]

// Covers: FR-UI-01, NFR-A11Y-01
it('UiSteps shows progress: a link back, the current step, and closed later steps', async () => {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: '/:any(.*)', component: { template: '<p/>' } }],
  })
  const wrapper = mount(UiSteps, { props: { steps }, global: { plugins: [router] } })
  await router.isReady()

  expect(wrapper.get('nav').attributes('aria-label')).toBe('Kampanya adımları')
  const items = wrapper.findAll('li')
  // Line breaks in the template leave a space before the comma; it reads the same.
  const text = (li: (typeof items)[number]) =>
    li.text().replace(/\s+/g, ' ').replace(' ,', ',').trim()
  expect(items.map(text)).toEqual([
    '1 Brief',
    '2 Kitle',
    '3 Mesajlar, henüz açılmadı',
    '4 Onay, henüz açılmadı',
    '5 Gönderim, henüz açılmadı',
  ])

  // Only the current step is marked, and only the finished one is a link.
  expect(items.map((li) => li.attributes('aria-current') ?? null)).toEqual([
    null,
    'step',
    null,
    null,
    null,
  ])
  const links = wrapper.findAll('a')
  expect(links).toHaveLength(1)
  expect(links[0]?.attributes('href')).toBe('/brief')
  // Later steps hold nothing focusable: no link, no button, no tabindex.
  for (const li of items.slice(2)) {
    expect(li.find('a, button, [tabindex]').exists()).toBe(false)
  }
  // The phone's one line says where the marketer is and what comes next; the list
  // already says it to screen readers, so the line is hidden from them.
  const caption = wrapper.get('.ui-steps-caption')
  expect(caption.text()).toBe('Adım 2/5: Kitle, sonra Mesajlar')
  expect(caption.attributes('aria-hidden')).toBe('true')
})
