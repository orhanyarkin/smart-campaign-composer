// Test support for the theme (FR-UI-02): a controllable prefers-color-scheme, and a
// clean page and module state for each test. jsdom has no matchMedia of its own.
import { vi } from 'vitest'

export interface FakeSystem {
  setDark(dark: boolean): void
}

/** Installs a matchMedia whose prefers-color-scheme answer the test controls. */
export function fakeSystemTheme(initiallyDark: boolean): FakeSystem {
  let dark = initiallyDark
  const listeners = new Set<(event: MediaQueryListEvent) => void>()
  const query = {
    get matches() {
      return dark
    },
    media: '(prefers-color-scheme: dark)',
    addEventListener: (_type: string, listener: (event: MediaQueryListEvent) => void) =>
      listeners.add(listener),
    removeEventListener: (_type: string, listener: (event: MediaQueryListEvent) => void) =>
      listeners.delete(listener),
  }
  vi.stubGlobal(
    'matchMedia',
    vi.fn((media: string) => {
      if (media !== '(prefers-color-scheme: dark)') {
        throw new Error(`unexpected media query ${media}`)
      }
      return query
    }),
  )
  return {
    setDark(next: boolean) {
      dark = next
      for (const listener of listeners) {
        listener({ matches: next } as MediaQueryListEvent)
      }
    },
  }
}

/** A fresh page: no stored choice, no data-theme, and the theme module reloaded. */
export function resetTheme() {
  window.localStorage.clear()
  document.documentElement.removeAttribute('data-theme')
  vi.resetModules()
}
