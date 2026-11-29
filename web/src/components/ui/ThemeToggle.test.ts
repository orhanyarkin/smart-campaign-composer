import { mount } from '@vue/test-utils'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { fakeSystemTheme, resetTheme } from '../../composables/themeTestSupport'

beforeEach(resetTheme)
afterEach(() => vi.unstubAllGlobals())

// Covers: FR-UI-02, NFR-A11Y-01
it('ThemeToggle switches theme and remembers the choice', async () => {
  fakeSystemTheme(false)
  const { default: ThemeToggle } = await import('./ThemeToggle.vue')
  const wrapper = mount(ThemeToggle)
  const button = wrapper.get('button')

  // A native button, so Enter and Space work; its name stays, aria-pressed says the state.
  expect(button.element.tagName).toBe('BUTTON')
  expect(button.attributes('type')).toBe('button')
  expect(button.text()).toBe('Koyu tema')
  expect(button.attributes('aria-pressed')).toBe('false')
  expect(document.documentElement.getAttribute('data-theme')).toBe('light')

  await button.trigger('click')
  expect(button.attributes('aria-pressed')).toBe('true')
  expect(document.documentElement.getAttribute('data-theme')).toBe('dark')
  expect(window.localStorage.getItem('scc-theme')).toBe('dark')
  wrapper.unmount()

  // A new page load with a light system: the stored choice wins.
  vi.resetModules()
  fakeSystemTheme(false)
  const { default: Reloaded } = await import('./ThemeToggle.vue')
  const again = mount(Reloaded)
  expect(again.get('button').attributes('aria-pressed')).toBe('true')
  expect(document.documentElement.getAttribute('data-theme')).toBe('dark')

  await again.get('button').trigger('click')
  expect(again.get('button').attributes('aria-pressed')).toBe('false')
  expect(window.localStorage.getItem('scc-theme')).toBe('light')
  again.unmount()
})
