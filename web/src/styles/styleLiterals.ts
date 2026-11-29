// The token-literal check (FR-UI-01): outside tokens.css, a colour, font, length or
// duration must come from a token. It reads CSS source, so it works on .css files and on
// the <style> blocks of .vue files.
//
// What it reports, in declarations (media query conditions are not declarations):
// - a colour literal: #hex, rgb(), hsl(), oklch(), color-mix() and the like, or a named
//   colour (transparent, currentColor and inherit are fine);
// - a length in px, rem, em, pt and other absolute units (0, %, fr, ch, vw, vh are fine);
// - a duration (200ms, 0.2s);
// - font-family, font-size, font-weight, line-height or letter-spacing without var();
// - a custom property definition: tokens are defined in tokens.css only.
// In templates it reports a static `style` attribute and a `:style` binding.
//
// A rule block right after a comment containing "literal-ok:" and a reason is skipped,
// so an exception is visible in review (the visually-hidden pattern in base.css).

const COLOR_FUNCTION = /\b(?:rgba?|hsla?|hwb|lab|lch|oklab|oklch|color-mix|color)\(/i
const HEX = /#[0-9a-f]{3,8}\b/i
const NAMED_COLOR =
  /\b(?:white|black|red|green|blue|yellow|orange|purple|gray|grey|silver|navy|teal|maroon|olive|lime|aqua|fuchsia|pink|brown|gold|indigo|violet|cyan|magenta)\b/i
const LENGTH = /(?<![\w-])-?\d*\.?\d+(?:px|rem|em|pt|pc|cm|mm|in|q)\b/i
const DURATION = /(?<![\w-])\d*\.?\d+m?s\b/i
const TYPE_PROPERTIES = new Set([
  'font',
  'font-family',
  'font-size',
  'font-weight',
  'line-height',
  'letter-spacing',
])

function checkDeclaration(property: string, value: string): string | null {
  const prop = property.trim().toLowerCase()
  const val = value.trim()
  if (prop.startsWith('--')) {
    return `defines ${prop}; tokens live in tokens.css`
  }
  if (
    TYPE_PROPERTIES.has(prop) &&
    !/^var\(--[\w-]+\)$/.test(val) &&
    !/^(inherit|normal|\d+%)$/.test(val)
  ) {
    return `${prop}: ${val} is not a token`
  }
  const valueWithoutVars = val.replace(/var\(--[\w-]+\)/g, '')
  if (
    HEX.test(valueWithoutVars) ||
    COLOR_FUNCTION.test(valueWithoutVars) ||
    NAMED_COLOR.test(valueWithoutVars)
  ) {
    return `${prop}: ${val} has a colour literal`
  }
  if (LENGTH.test(valueWithoutVars)) {
    return `${prop}: ${val} has a length literal`
  }
  if (DURATION.test(valueWithoutVars)) {
    return `${prop}: ${val} has a duration literal`
  }
  return null
}

/** The literals in one piece of CSS source, each as "line N: reason". */
export function cssLiterals(css: string, firstLine = 1): string[] {
  const found: string[] = []
  let line = firstLine
  let depth = 0
  let exemptDepth = -1
  let exemptNext = false
  let buffer = ''
  let bufferLine = line
  let i = 0
  while (i < css.length) {
    const ch = css[i] as string
    if (ch === '/' && css[i + 1] === '*') {
      const end = css.indexOf('*/', i + 2)
      const comment = css.slice(i, end < 0 ? css.length : end + 2)
      if (comment.includes('literal-ok:')) {
        exemptNext = true
      }
      line += comment.split('\n').length - 1
      i += comment.length
      continue
    }
    if (ch === '\n') {
      line += 1
    }
    if (ch === '{') {
      depth += 1
      if (exemptNext && exemptDepth < 0 && !buffer.trim().startsWith('@')) {
        exemptDepth = depth
      }
      exemptNext = false
      buffer = ''
      bufferLine = line
    } else if (ch === ';' || ch === '}') {
      const statement = buffer.trim()
      const colon = statement.indexOf(':')
      if (depth > 0 && colon > 0 && exemptDepth < 0 && !statement.startsWith('@')) {
        const reason = checkDeclaration(statement.slice(0, colon), statement.slice(colon + 1))
        if (reason) {
          found.push(`line ${bufferLine + leadingNewlines(buffer)}: ${reason}`)
        }
      }
      if (ch === '}') {
        if (depth === exemptDepth) {
          exemptDepth = -1
        }
        depth -= 1
      }
      buffer = ''
      bufferLine = line
    } else {
      buffer += ch
    }
    i += 1
  }
  return found
}

function leadingNewlines(text: string): number {
  const match = /^\s*/.exec(text)
  return match ? match[0].split('\n').length - 1 : 0
}

/** The literals in a .vue file: its <style> blocks, and style bindings in the template. */
export function vueLiterals(source: string): string[] {
  const found: string[] = []
  for (const match of source.matchAll(/<style[^>]*>([\s\S]*?)<\/style>/g)) {
    const start = source.slice(0, (match.index ?? 0) + match[0].indexOf('>') + 1)
    found.push(...cssLiterals(match[1] ?? '', start.split('\n').length))
  }
  const template = /<template>([\s\S]*)<\/template>/.exec(source)?.[1] ?? ''
  if (/\s(?::|v-bind:)?style\s*=/.test(template)) {
    found.push('the template sets a style attribute or binding; use a class and tokens')
  }
  return found
}
