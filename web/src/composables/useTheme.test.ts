import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import themeInitSource from '../../public/theme-init.js?raw'
import { fakeSystemTheme, resetTheme } from './themeTestSupport'

const html = () => document.documentElement.getAttribute('data-theme')

beforeEach(resetTheme)
afterEach(() => vi.unstubAllGlobals())

// Covers: FR-UI-02
it('theme follows system preference until the user picks one', async () => {
  const system = fakeSystemTheme(true)
  const { useTheme, THEME_STORAGE_KEY } = await import('./useTheme')
  const { theme, toggle } = useTheme()

  // No stored choice: the system decides, and a change of the system is followed.
  expect(theme.value).toBe('dark')
  expect(html()).toBe('dark')
  system.setDark(false)
  expect(theme.value).toBe('light')
  expect(html()).toBe('light')

  // The user picks dark: it is stored, and the system no longer decides.
  toggle()
  expect(theme.value).toBe('dark')
  expect(window.localStorage.getItem(THEME_STORAGE_KEY)).toBe('dark')
  system.setDark(false)
  system.setDark(true)
  system.setDark(false)
  expect(theme.value).toBe('dark')
  expect(html()).toBe('dark')

  // On the next visit the stored choice wins over a light system.
  vi.resetModules()
  const reloaded = await import('./useTheme')
  expect(reloaded.useTheme().theme.value).toBe('dark')
})

// Covers: FR-UI-02
it('theme-init applies the stored choice or the system theme before the app starts', async () => {
  const run = () => new Function(themeInitSource)()
  const { THEME_STORAGE_KEY } = await import('./useTheme')

  // The script runs from index.html before any module; it reads the same key.
  expect(themeInitSource).toContain(`'${THEME_STORAGE_KEY}'`)

  fakeSystemTheme(true)
  run()
  expect(html()).toBe('dark')

  fakeSystemTheme(false)
  run()
  expect(html()).toBe('light')

  window.localStorage.setItem(THEME_STORAGE_KEY, 'dark')
  run()
  expect(html()).toBe('dark')

  // A value that is not a theme is ignored, and the system decides.
  window.localStorage.setItem(THEME_STORAGE_KEY, 'purple')
  run()
  expect(html()).toBe('light')
})
