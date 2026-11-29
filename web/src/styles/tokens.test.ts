import { describe, expect, it } from 'vitest'
import tokensCss from './tokens.css?raw'
import { contrast, inSrgbGamut, readTokens, resolveColor, themeVars } from './tokenMath'

const tokens = readTokens(tokensCss)
const THEMES = {
  light: themeVars(tokens, null),
  dark: themeVars(tokens, ":root[data-theme='dark']"),
}

// Every foreground/background pair the components use, with the WCAG 2.2 AA minimum:
// 4.5:1 for text, 3:1 for UI components and the focus ring (NFR-A11Y-01). Add a pair
// here when a component puts a new token on a new surface.
const TEXT = 4.5
const UI = 3
const PAIRS: ReadonlyArray<readonly [fg: string, bg: string, min: number, where: string]> = [
  ['--text', '--page', TEXT, 'page text'],
  ['--text', '--surface', TEXT, 'panel text'],
  ['--text', '--surface-2', TEXT, 'tiles, badges, banners'],
  ['--text-muted', '--page', TEXT, 'page intro'],
  ['--text-muted', '--surface', TEXT, 'labels, hints'],
  ['--text-muted', '--surface-2', TEXT, 'tile labels, disabled buttons'],
  ['--primary-fg', '--primary', TEXT, 'primary button'],
  ['--primary-fg', '--primary-hover', TEXT, 'primary button, hovered'],
  ['--primary', '--page', TEXT, 'current step, links'],
  ['--primary', '--danger-tint', TEXT, 'link in a danger banner'],
  ['--primary', '--warning-tint', TEXT, 'link in a warning banner'],
  ['--success', '--page', TEXT, 'status text'],
  ['--warning', '--page', TEXT, 'status text'],
  ['--danger', '--page', TEXT, 'status text, field error'],
  ['--info', '--page', TEXT, 'status text'],
  ['--danger', '--surface', TEXT, 'field error under an input'],
  ['--text', '--warning-tint', TEXT, 'warning banner text'],
  ['--text', '--danger-tint', TEXT, 'danger banner text'],
  ['--text', '--info-tint', TEXT, 'info banner text'],
  ['--warning', '--warning-tint', UI, 'warning banner icon'],
  ['--danger', '--danger-tint', UI, 'danger banner icon'],
  ['--info', '--info-tint', UI, 'info banner icon'],
  ['--border-strong', '--surface', UI, 'input and secondary button edge'],
  ['--border-strong', '--page', UI, 'upcoming step marker'],
  ['--primary', '--surface', UI, 'primary button on an input surface'],
  ['--ring', '--page', UI, 'focus ring on the page'],
  ['--ring', '--surface', UI, 'focus ring on an input'],
  ['--ring', '--surface-2', UI, 'focus ring on a hovered control'],
]

describe('colour maths', () => {
  // Covers: NFR-A11Y-01
  it('the contrast maths gives 21:1 for white on black and 1:1 for a colour on itself', () => {
    const white = { L: 1, a: 0, b: 0 }
    const black = { L: 0, a: 0, b: 0 }
    expect(contrast(white, black)).toBeCloseTo(21, 2)
    expect(contrast(black, white)).toBeCloseTo(21, 2)
    expect(contrast(white, white)).toBeCloseTo(1, 5)
  })
})

// Covers: NFR-A11Y-01, FR-UI-02
it('token colour pairs meet WCAG AA contrast in both themes', () => {
  const failures: string[] = []
  for (const [theme, vars] of Object.entries(THEMES)) {
    for (const [fg, bg, min, where] of PAIRS) {
      const ratio = contrast(resolveColor(fg, vars), resolveColor(bg, vars))
      if (ratio < min) {
        failures.push(
          `${theme}: ${fg} on ${bg} (${where}) is ${ratio.toFixed(2)}:1, needs ${min}:1`,
        )
      }
    }
  }
  expect(failures).toEqual([])
})

// Covers: FR-UI-01, FR-UI-02
it('every colour token is in the sRGB gamut and defined for both themes', () => {
  const light = tokens.get(':root') ?? new Map<string, string>()
  const dark = tokens.get(":root[data-theme='dark']") ?? new Map<string, string>()
  // A theme colour in :root must be redefined for dark, and dark may not add new names.
  const themed = [...light.entries()].filter(([, value]) => value.startsWith('oklch('))
  expect(themed.length).toBeGreaterThan(10)
  for (const [name] of themed) {
    expect(dark.has(name), `${name} has no dark value`).toBe(true)
  }
  for (const name of dark.keys()) {
    expect(light.has(name), `${name} exists only in dark`).toBe(true)
  }
  for (const [theme, vars] of Object.entries(THEMES)) {
    for (const [name] of themed) {
      expect(inSrgbGamut(resolveColor(name, vars)), `${theme} ${name} is out of gamut`).toBe(true)
    }
  }
})

// Covers: NFR-A11Y-01
it('motion durations are zero under reduced motion', () => {
  const durations = [...(tokens.get(':root')?.keys() ?? [])].filter((name) =>
    name.startsWith('--dur-'),
  )
  expect(durations.length).toBeGreaterThan(0)
  const reduced = tokens.get('@media (prefers-reduced-motion: reduce) > :root')
  expect(reduced, 'tokens.css has no reduced-motion block').toBeDefined()
  for (const name of durations) {
    expect(reduced?.get(name), `${name} under reduced motion`).toMatch(/^0(ms|s)?$/)
  }
})
