import { readFileSync } from 'node:fs'
import { createRequire } from 'node:module'
import { dirname, join } from 'node:path'
import { brotliDecompressSync } from 'node:zlib'
import { expect, it } from 'vitest'

// The font the app ships must keep every Turkish letter, the circumflexed ones included
// (the user's rule, slice 2): only the model is asked not to write them, names and
// brands still may. Dependabot proposes updates of the font, so the check reads the files
// the build bundles: for each letter, the @font-face whose unicode-range covers it, and
// that woff2 file's character map.

// ç ğ ı ö ş ü and their capitals, İ, and â î û with their capitals.
const TURKISH = 'çğıöşüÇĞIİÖŞÜâîûÂÎÛ'

const require = createRequire(import.meta.url)
// The stylesheet main.ts imports.
const cssPath = require.resolve('@fontsource-variable/geist/wght.css')

interface Face {
  file: string
  ranges: Array<[number, number]>
}

function faces(css: string): Face[] {
  const out: Face[] = []
  for (const block of css.split('@font-face').slice(1)) {
    const file = /url\(\.\/([^)]+\.woff2)\)/.exec(block)?.[1]
    const range = /unicode-range:\s*([^;]+);/.exec(block)?.[1]
    if (!file || !range || !/font-style:\s*normal/.test(block)) {
      continue
    }
    const ranges = range.split(',').map((r): [number, number] => {
      const [lo, hi] = r.trim().replace(/^U\+/i, '').split('-')
      const start = parseInt(lo ?? '', 16)
      return [start, hi ? parseInt(hi, 16) : start]
    })
    out.push({ file, ranges })
  }
  return out
}

/** The decompressed table data of a woff2 file, by tag (WOFF2 spec, section 5). */
function woff2Tables(data: Buffer): Map<string, Buffer> {
  expect(data.toString('latin1', 0, 4)).toBe('wOF2')
  const numTables = data.readUInt16BE(12)
  const KNOWN = [
    'cmap',
    'head',
    'hhea',
    'hmtx',
    'maxp',
    'name',
    'OS/2',
    'post',
    'cvt ',
    'fpgm',
    'glyf',
    'loca',
    'prep',
  ]
  let at = 48
  const base128 = () => {
    let v = 0
    for (let i = 0; i < 5; i++) {
      const b = data[at++] ?? 0
      v = v * 128 + (b & 0x7f)
      if ((b & 0x80) === 0) {
        return v
      }
    }
    throw new Error('bad UIntBase128')
  }
  const dir: Array<{ tag: string; length: number }> = []
  for (let i = 0; i < numTables; i++) {
    const flags = data[at++] ?? 0
    let tag = KNOWN[flags & 0x3f] ?? '????'
    if ((flags & 0x3f) === 63) {
      tag = data.toString('latin1', at, at + 4)
      at += 4
    }
    const version = flags >> 6
    const origLength = base128()
    // glyf and loca are transformed unless the version is 3; any other table only when
    // its version is not 0.
    const transformed = tag === 'glyf' || tag === 'loca' ? version !== 3 : version !== 0
    dir.push({ tag, length: transformed ? base128() : origLength })
  }
  const compressedLength = data.readUInt32BE(20)
  const stream = brotliDecompressSync(data.subarray(at, at + compressedLength))
  const tables = new Map<string, Buffer>()
  let offset = 0
  for (const t of dir) {
    tables.set(t.tag, stream.subarray(offset, offset + t.length))
    offset += t.length
  }
  return tables
}

/** Whether a cmap maps the code point to a glyph (formats 4 and 12). */
function hasGlyph(cmap: Buffer, cp: number): boolean {
  const count = cmap.readUInt16BE(2)
  for (let i = 0; i < count; i++) {
    const sub = cmap.readUInt32BE(4 + i * 8 + 4)
    const format = cmap.readUInt16BE(sub)
    if (format === 12) {
      const groups = cmap.readUInt32BE(sub + 12)
      for (let g = 0; g < groups; g++) {
        const p = sub + 16 + g * 12
        if (cp >= cmap.readUInt32BE(p) && cp <= cmap.readUInt32BE(p + 4)) {
          return true
        }
      }
    } else if (format === 4 && cp <= 0xffff) {
      const segs = cmap.readUInt16BE(sub + 6) / 2
      const ends = sub + 14
      const starts = ends + segs * 2 + 2
      const deltas = starts + segs * 2
      const rangeOffsets = deltas + segs * 2
      for (let s = 0; s < segs; s++) {
        const end = cmap.readUInt16BE(ends + s * 2)
        const start = cmap.readUInt16BE(starts + s * 2)
        if (cp < start || cp > end) {
          continue
        }
        const ro = cmap.readUInt16BE(rangeOffsets + s * 2)
        let glyph: number
        if (ro === 0) {
          glyph = (cp + cmap.readInt16BE(deltas + s * 2)) & 0xffff
        } else {
          glyph = cmap.readUInt16BE(rangeOffsets + s * 2 + ro + (cp - start) * 2)
          glyph = glyph === 0 ? 0 : (glyph + cmap.readInt16BE(deltas + s * 2)) & 0xffff
        }
        if (glyph !== 0) {
          return true
        }
      }
    }
  }
  return false
}

// Covers: FR-UI-01
it('shipped font files carry every Turkish letter', () => {
  const list = faces(readFileSync(cssPath, 'utf8'))
  expect(list.length).toBeGreaterThan(0)
  const cmaps = new Map<string, Buffer>()
  for (const letter of TURKISH) {
    const cp = letter.codePointAt(0) ?? 0
    // Overlapping faces are tried from the last one defined (CSS Fonts 4, "unicode-range"),
    // and the browser moves on when a file lacks the glyph: so some covering file must
    // have it.
    const covering = list.filter((f) => f.ranges.some(([lo, hi]) => cp >= lo && cp <= hi)).reverse()
    expect(covering.length, `no @font-face covers ${letter}`).toBeGreaterThan(0)
    const found = covering.some((face) => {
      if (!cmaps.has(face.file)) {
        cmaps.set(
          face.file,
          woff2Tables(readFileSync(join(dirname(cssPath), face.file))).get('cmap') ??
            Buffer.alloc(0),
        )
      }
      return hasGlyph(cmaps.get(face.file) ?? Buffer.alloc(0), cp)
    })
    expect(found, `no shipped file has a glyph for ${letter}`).toBe(true)
  }
  // The check can fail: a letter no shipped file has is reported.
  const latin = list.find((f) => f.file.includes('latin-wght-normal'))
  expect(latin).toBeDefined()
  if (latin) {
    const cmap =
      woff2Tables(readFileSync(join(dirname(cssPath), latin.file))).get('cmap') ?? Buffer.alloc(0)
    expect(hasGlyph(cmap, 0x0915)).toBe(false) // Devanagari KA
  }
})
