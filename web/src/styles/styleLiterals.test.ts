import { expect, it } from 'vitest'
import { cssLiterals, vueLiterals } from './styleLiterals'

// Every stylesheet and component of the app, as source text. tokens.css is the one place
// where values are allowed, so it is left out.
const sources = import.meta.glob<string>(['../**/*.vue', '../**/*.css', '!./tokens.css'], {
  query: '?raw',
  import: 'default',
  eager: true,
})

// Covers: FR-UI-01
it('styles use only design tokens outside tokens.css', () => {
  const names = Object.keys(sources)
  // The check must really see the files, or an empty glob would pass.
  expect(names).toContain('./base.css')
  expect(names).toContain('../views/StatusView.vue')
  expect(names.some((name) => name.endsWith('tokens.css'))).toBe(false)
  for (const name of names) {
    expect(sources[name]?.length ?? 0, `${name} was read as empty`).toBeGreaterThan(0)
  }

  const findings = Object.entries(sources).flatMap(([name, source]) =>
    (name.endsWith('.vue') ? vueLiterals(source) : cssLiterals(source)).map(
      (finding) => `${name} ${finding}`,
    ),
  )
  expect(findings).toEqual([])
})

// Covers: FR-CNT-13
it('copy renders without ligatures so the screen shows the characters sent', () => {
  // Geist draws "->" (the default SMS footer has it) as one arrow, a character the SMS
  // does not hold; the root rule turns every ligature off.
  const root = /^html\s*\{[^}]*\}/m.exec(sources['./base.css'] ?? '')?.[0] ?? ''
  expect(root).toContain('font-family: var(--font-sans)')
  expect(root).toContain('font-variant-ligatures: none')
})

// Covers: FR-UI-01
it('the token-literal check flags literals and accepts tokens', () => {
  const flagged = [
    '.a { color: #fff; }',
    '.a { background: oklch(0.5 0.1 200); }',
    '.a { border-color: color-mix(in oklab, var(--danger) 30%, transparent); }',
    '.a { color: red; }',
    '.a { padding: 12px; }',
    '.a { margin: 0 0.5rem; }',
    '.a { gap: 1em; }',
    '.a { transition: opacity 200ms ease; }',
    '.a { animation-duration: 0.2s; }',
    '.a { font-family: Arial, sans-serif; }',
    '.a { font-size: 14px; }',
    '.a { font-weight: 600; }',
    '.a { line-height: 1.4; }',
    '.a { --brand: var(--primary); }',
    '@media (min-width: 40rem) { .a { padding: 8px; } }',
  ]
  for (const css of flagged) {
    expect(cssLiterals(css), css).toHaveLength(1)
  }

  const accepted = [
    '.a { color: var(--text); background: var(--surface-2); }',
    '.a { padding: var(--space-2) var(--space-4); margin: 0 auto; }',
    '.a { border: var(--border-width) solid transparent; }',
    '.a { transition: color var(--dur-fast) var(--ease-out); }',
    '.a { font-size: var(--font-size-sm); font-weight: var(--font-weight-medium); }',
    '.a { font: inherit; color: currentColor; width: 100%; grid-template-columns: 1fr 2fr; }',
    '.a { max-width: var(--measure); min-height: 100vh; }',
    '.a:not(:disabled):hover { color: var(--text); }',
    '@media (min-width: 40rem) { .a { gap: var(--space-6); } }',
    '/* literal-ok: a 1px clip box for screen-reader text */\n.sr { width: 1px; margin: -1px; }',
  ]
  for (const css of accepted) {
    expect(cssLiterals(css), css).toEqual([])
  }
  // The exemption covers only the block right after its comment.
  expect(cssLiterals('/* literal-ok: x */ .a { width: 1px; } .b { width: 1px; }')).toHaveLength(1)

  expect(vueLiterals('<template><p style="color: red">x</p></template>')).toHaveLength(1)
  expect(vueLiterals('<template><p :style="{ color: c }">x</p></template>')).toHaveLength(1)
  expect(
    vueLiterals(
      '<template><p class="x">x</p></template>\n<style scoped>\n.x {\n  gap: 4px;\n}\n</style>',
    ),
  ).toEqual(['line 4: gap: 4px has a length literal'])
})
