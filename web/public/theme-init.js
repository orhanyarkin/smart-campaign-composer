// Applies the theme before the first paint (FR-UI-02), so the page never flashes the
// wrong theme. It is a plain script loaded from index.html, not inline, because the
// Content-Security-Policy allows scripts from 'self' only (nginx.conf).
//
// The stored choice wins; without one, the system preference decides. The app then
// takes over in src/composables/useTheme.ts, which uses the same storage key.
;(function () {
  var stored = null
  try {
    stored = window.localStorage.getItem('scc-theme')
  } catch {
    // Storage can be blocked; the system preference still applies.
  }
  var theme =
    stored === 'light' || stored === 'dark'
      ? stored
      : window.matchMedia && window.matchMedia('(prefers-color-scheme: dark)').matches
        ? 'dark'
        : 'light'
  document.documentElement.setAttribute('data-theme', theme)
})()
