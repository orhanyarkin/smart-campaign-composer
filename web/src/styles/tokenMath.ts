// Test support for the design tokens (FR-UI-01, NFR-A11Y-01): reads the custom
// properties of tokens.css by the selector they sit under, resolves a colour token to
// OKLab, and computes WCAG contrast. No dependency: the OKLab and sRGB matrices are
// Björn Ottosson's (https://bottosson.github.io/posts/oklab/), and the contrast formula
// is WCAG 2's relative luminance on linear-light sRGB.

/** The custom properties under each selector chain, e.g. ":root" or
 * "@media (prefers-reduced-motion: reduce) > :root". */
export type TokenMap = Map<string, Map<string, string>>

export function readTokens(css: string): TokenMap {
  const text = css.replace(/\/\*[\s\S]*?\*\//g, '')
  const tokens: TokenMap = new Map()
  const stack: string[] = []
  let buffer = ''
  for (const ch of text) {
    if (ch === '{') {
      stack.push(buffer.trim().replace(/\s+/g, ' '))
      buffer = ''
    } else if (ch === '}' || ch === ';') {
      const statement = buffer.trim()
      buffer = ''
      const colon = statement.indexOf(':')
      if (statement.startsWith('--') && colon > 0) {
        const context = stack.join(' > ')
        const map = tokens.get(context) ?? new Map<string, string>()
        map.set(statement.slice(0, colon).trim(), statement.slice(colon + 1).trim())
        tokens.set(context, map)
      }
      if (ch === '}') {
        stack.pop()
      }
    } else {
      buffer += ch
    }
  }
  return tokens
}

export interface Oklab {
  L: number
  a: number
  b: number
}

function parseOklch(value: string): Oklab | null {
  const match = /^oklch\(\s*([\d.]+)\s+([\d.]+)\s+([\d.]+)\s*\)$/.exec(value)
  if (!match) {
    return null
  }
  const [L, C, H] = match.slice(1).map(Number) as [number, number, number]
  const h = (H * Math.PI) / 180
  return { L, a: C * Math.cos(h), b: C * Math.sin(h) }
}

/**
 * Resolves a colour token for one theme: `vars` holds that theme's custom properties
 * (the :root values with the theme's own on top). Understands oklch() and
 * `color-mix(in oklab, var(--x) <p>, var(--y))`, the only forms tokens.css uses for a
 * colour that text or a control sits on.
 */
export function resolveColor(name: string, vars: Map<string, string>, depth = 0): Oklab {
  if (depth > 8) {
    throw new Error(`token ${name}: too many var() levels`)
  }
  const value = vars.get(name)
  if (value === undefined) {
    throw new Error(`token ${name} is not defined`)
  }
  const plain = parseOklch(value)
  if (plain) {
    return plain
  }
  const mix = /^color-mix\(in oklab,\s*var\((--[\w-]+)\)\s+([^,]+),\s*var\((--[\w-]+)\)\s*\)$/.exec(
    value,
  )
  if (mix) {
    const [, first, amount, second] = mix as unknown as [string, string, string, string]
    const percent = amount.trim().startsWith('var(')
      ? vars.get(amount.trim().slice(4, -1))
      : amount.trim()
    const p = Number.parseFloat(percent ?? '') / 100
    if (!Number.isFinite(p)) {
      throw new Error(`token ${name}: cannot read the mix amount ${amount}`)
    }
    const x = resolveColor(first, vars, depth + 1)
    const y = resolveColor(second, vars, depth + 1)
    return { L: x.L * p + y.L * (1 - p), a: x.a * p + y.a * (1 - p), b: x.b * p + y.b * (1 - p) }
  }
  throw new Error(`token ${name}: unsupported colour value ${value}`)
}

/** Linear-light sRGB, before clamping; outside [0, 1] means out of gamut. */
export function linearSrgb({ L, a, b }: Oklab): [number, number, number] {
  const l = (L + 0.3963377774 * a + 0.2158037573 * b) ** 3
  const m = (L - 0.1055613458 * a - 0.0638541728 * b) ** 3
  const s = (L - 0.0894841775 * a - 1.291485548 * b) ** 3
  return [
    4.0767416621 * l - 3.3077115913 * m + 0.2309699292 * s,
    -1.2684380046 * l + 2.6097574011 * m - 0.3413193965 * s,
    -0.0041960863 * l - 0.7034186147 * m + 1.707614701 * s,
  ]
}

export function inSrgbGamut(color: Oklab, tolerance = 0.002): boolean {
  return linearSrgb(color).every((c) => c >= -tolerance && c <= 1 + tolerance)
}

export function relativeLuminance(color: Oklab): number {
  const [r, g, b] = linearSrgb(color).map((c) => Math.min(1, Math.max(0, c))) as [
    number,
    number,
    number,
  ]
  return 0.2126 * r + 0.7152 * g + 0.0722 * b
}

export function contrast(x: Oklab, y: Oklab): number {
  const [hi, lo] = [relativeLuminance(x), relativeLuminance(y)].sort((p, q) => q - p) as [
    number,
    number,
  ]
  return (hi + 0.05) / (lo + 0.05)
}

/** One theme's custom properties: the :root ones, with the theme block's on top. */
export function themeVars(tokens: TokenMap, themeSelector: string | null): Map<string, string> {
  const vars = new Map(tokens.get(':root') ?? [])
  if (themeSelector) {
    for (const [key, value] of tokens.get(themeSelector) ?? []) {
      vars.set(key, value)
    }
  }
  return vars
}
