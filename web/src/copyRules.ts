// The copy check of FR-UI-03: no semicolon inside a sentence the marketer reads (the
// user's rule of 2026-12-02, ui-taste "Don't": it reads as AI-written). It reads the
// source, so it holds for every state of a screen, also those no test renders: every
// string literal and template-literal part of a script, and every text node and
// attribute value of a Vue template, with the comments left out.
//
// A text counts as copy when it has a Turkish letter inside a word ("değişti", not the
// lone "â, î" an English message may name), so a Turkish sentence without one is not
// seen. A separator made of a semicolon ('; ') joins copy at run time, so it
// breaks the rule wherever it is. A colon that chains two clauses is in the same rule,
// but only review catches it: the check cannot tell it from a label ("SMS:").

/** A text of the source and the line it starts on. */
export type SourceText = { line: number; text: string }

const TURKISH = /\p{L}[çğıöşüÇĞİÖŞÜâîû]|[çğıöşüÇĞİÖŞÜâîû]\p{L}/u
// An entity such as &nbsp; renders as a character, so it counts as a space: "yok;&nbsp;devam"
// still breaks the rule, and the entity's own ";" never does.
const ENTITY = /&#?\w+;/g
const SEPARATOR = /^\s*;\s+$/
const INSIDE = /;\s/

/** Whether a text breaks the rule: Turkish copy with a semicolon before more text, or a separator. */
export function breaksRule(text: string): boolean {
  const plain = text.replace(ENTITY, ' ')
  return SEPARATOR.test(plain) || (TURKISH.test(plain) && INSIDE.test(plain))
}

/** The texts of a source that break the rule, as "line: text". */
export function copyFindings(texts: SourceText[]): string[] {
  return texts
    .filter((t) => breaksRule(t.text))
    .map((t) => `${t.line}: ${t.text.trim().replace(/\s+/g, ' ')}`)
}

const lineOf = (source: string, index: number) => source.slice(0, index).split('\n').length

const ESCAPES: Record<string, string> = { n: '\n', r: '\r', t: '\t' }

/**
 * A literal's text as the page shows it: "\n", "\u00a0" and the like become the
 * characters they stand for, so "yok;\u00a0devam" breaks the rule as it renders (the
 * slice-reviewer's m7, 11b). Template expressions are cut out before this runs.
 */
export function decodeEscapes(raw: string): string {
  return raw.replace(
    /\\(u\{([0-9a-fA-F]+)\}|u([0-9a-fA-F]{4})|x([0-9a-fA-F]{2})|[\s\S])/g,
    (_, e: string, braced?: string, u4?: string, x2?: string) => {
      const hex = braced ?? u4 ?? x2
      return hex !== undefined ? String.fromCodePoint(parseInt(hex, 16)) : (ESCAPES[e] ?? e)
    },
  )
}

/** Characters after which a slash starts a regular expression, not a division. */
const BEFORE_REGEX = new Set([...'(,=:[!&|?{};+-*%<>~^'])
const WORDS_BEFORE_REGEX = new Set(['return', 'typeof', 'case', 'in', 'of', 'void'])

/**
 * The string literals and template-literal parts of a script (TypeScript or a template
 * expression). `firstLine` is the line the script starts on in its file.
 */
export function scriptTexts(source: string, firstLine = 1): SourceText[] {
  const out: SourceText[] = []
  const push = (start: number, end: number) =>
    out.push({
      line: firstLine + lineOf(source, start) - 1,
      text: decodeEscapes(source.slice(start, end)),
    })
  let i = 0
  let prev = ''

  const slashStartsRegex = () => {
    if (prev === '' || BEFORE_REGEX.has(prev)) {
      return true
    }
    const word = /([A-Za-z_$][\w$]*)\s*$/.exec(source.slice(0, i))?.[1]
    return word !== undefined && WORDS_BEFORE_REGEX.has(word)
  }

  const quoted = (quote: string) => {
    const start = ++i
    while (i < source.length && source[i] !== quote && source[i] !== '\n') {
      i += source[i] === '\\' ? 2 : 1
    }
    push(start, i)
    i++
  }

  const regex = () => {
    i++
    let inClass = false
    while (i < source.length && source[i] !== '\n') {
      const c = source[i]
      if (c === '\\') {
        i += 2
        continue
      }
      if (c === '/' && !inClass) {
        break
      }
      inClass = c === '[' ? true : c === ']' ? false : inClass
      i++
    }
    i++
    while (i < source.length && /[a-z]/.test(source[i] ?? '')) {
      i++
    }
  }

  const template = () => {
    let start = ++i
    while (i < source.length) {
      const c = source[i]
      if (c === '\\') {
        i += 2
      } else if (c === '`') {
        push(start, i)
        i++
        return
      } else if (c === '$' && source[i + 1] === '{') {
        push(start, i)
        i += 2
        code(true)
        start = i
      } else {
        i++
      }
    }
    push(start, i)
  }

  // Reads code to the end, or, inside a template literal, to the brace that closes its
  // expression.
  const code = (inExpression: boolean) => {
    let depth = 0
    while (i < source.length) {
      const c = source[i] ?? ''
      const next = source[i + 1]
      if (c === '/' && next === '/') {
        const end = source.indexOf('\n', i)
        i = end < 0 ? source.length : end
      } else if (c === '/' && next === '*') {
        const end = source.indexOf('*/', i + 2)
        i = end < 0 ? source.length : end + 2
      } else if (c === "'" || c === '"') {
        quoted(c)
        prev = c
      } else if (c === '`') {
        template()
        prev = c
      } else if (c === '/' && slashStartsRegex()) {
        regex()
        prev = ')'
      } else {
        if (c === '{') {
          depth++
        } else if (c === '}') {
          if (inExpression && depth === 0) {
            i++
            return
          }
          depth--
        }
        if (!/\s/.test(c)) {
          prev = c
        }
        i++
      }
    }
  }

  code(false)
  return out
}

/**
 * The texts of a Vue template: the static text of every text node and every plain
 * attribute value, and the string literals of every `{{ }}` and bound attribute.
 */
export function templateTexts(template: string, firstLine = 1): SourceText[] {
  const source = template.replace(/<!--[\s\S]*?-->/g, (c) => c.replace(/[^\n]/g, ' '))
  const out: SourceText[] = []
  const lineAt = (index: number) => firstLine + lineOf(source, index) - 1
  const text = (start: number, end: number) => {
    const node = source.slice(start, end)
    let rest = node
    for (const m of node.matchAll(/\{\{([\s\S]*?)\}\}/g)) {
      const at = start + (m.index ?? 0) + 2
      out.push(...scriptTexts(m[1] ?? '', lineAt(at)))
      rest = rest.replace(m[0], ' ')
    }
    out.push({ line: lineAt(start), text: rest })
  }
  let i = 0
  while (i < source.length) {
    if (source[i] !== '<') {
      const end = source.indexOf('<', i)
      text(i, end < 0 ? source.length : end)
      i = end < 0 ? source.length : end
      continue
    }
    // A tag runs to the first ">" outside quotes: a bound value may hold one.
    let end = i + 1
    let quote = ''
    while (end < source.length && (quote !== '' || source[end] !== '>')) {
      const c = source[end] ?? ''
      quote = quote === '' ? (c === '"' || c === "'" ? c : '') : c === quote ? '' : quote
      end++
    }
    const tag = source.slice(i, end)
    for (const m of tag.matchAll(/([:@#]?[\w.:-]+)\s*=\s*("([^"]*)"|'([^']*)')/g)) {
      const name = m[1] ?? ''
      const value = m[3] ?? m[4] ?? ''
      const at = lineAt(i + (m.index ?? 0))
      if (/^[:@#]|^v-/.test(name)) {
        out.push(...scriptTexts(value, at))
      } else {
        out.push({ line: at, text: value })
      }
    }
    i = end + 1
  }
  return out
}

/** The texts of a single-file component: its template and its scripts, not its style. */
export function vueTexts(source: string): SourceText[] {
  const out: SourceText[] = []
  const open = /<template(\s[^>]*)?>/.exec(source)
  const close = source.lastIndexOf('</template>')
  if (open && close > open.index) {
    const start = open.index + open[0].length
    out.push(...templateTexts(source.slice(start, close), lineOf(source, start)))
  }
  for (const m of source.matchAll(/<script[^>]*>([\s\S]*?)<\/script>/g)) {
    const start = (m.index ?? 0) + m[0].indexOf('>') + 1
    out.push(...scriptTexts(m[1] ?? '', lineOf(source, start)))
  }
  return out
}
