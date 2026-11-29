import { readonly, shallowRef } from 'vue'

// Light and dark themes (FR-UI-02). The theme lives on <html data-theme>, so the whole
// app shares one state. public/theme-init.js has already set the attribute before the
// first paint; this module takes over from there:
// - with no stored choice, the theme follows the system, also when it changes;
// - a choice made with the toggle is stored and wins over the system from then on.

export type Theme = 'light' | 'dark'

/** The localStorage key; public/theme-init.js reads the same one. */
export const THEME_STORAGE_KEY = 'scc-theme'
const SYSTEM_DARK = '(prefers-color-scheme: dark)'

const theme = shallowRef<Theme>('light')
const choice = shallowRef<Theme | null>(null)
let media: MediaQueryList | null = null
let started = false

function isTheme(value: unknown): value is Theme {
  return value === 'light' || value === 'dark'
}

function readChoice(): Theme | null {
  try {
    const stored = window.localStorage.getItem(THEME_STORAGE_KEY)
    return isTheme(stored) ? stored : null
  } catch {
    return null // storage can be blocked; the system preference still applies
  }
}

function systemTheme(): Theme {
  return media?.matches ? 'dark' : 'light'
}

function apply(next: Theme) {
  theme.value = next
  document.documentElement.setAttribute('data-theme', next)
}

// Runs once for the app. The system listener lives as long as the page, like the theme.
function start() {
  if (started) {
    return
  }
  started = true
  media = typeof window.matchMedia === 'function' ? window.matchMedia(SYSTEM_DARK) : null
  choice.value = readChoice()
  apply(choice.value ?? systemTheme())
  media?.addEventListener('change', () => {
    if (choice.value === null) {
      apply(systemTheme())
    }
  })
}

function setTheme(next: Theme) {
  choice.value = next
  try {
    window.localStorage.setItem(THEME_STORAGE_KEY, next)
  } catch {
    // Not stored: the choice still holds until the page is reloaded.
  }
  apply(next)
}

function toggle() {
  setTheme(theme.value === 'dark' ? 'light' : 'dark')
}

export function useTheme() {
  start()
  return { theme: readonly(theme), setTheme, toggle }
}
