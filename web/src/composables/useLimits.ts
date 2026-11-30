import { runeCount, type ContentField, type RenderContext } from '../api/campaigns'

// The live counters (FR-CNT-10): the same worst-case render as the backend's
// internal/content/limits.go, so the number on screen is the one the validator counts.
// It is information; the backend's check is the authority (FR-CNT-03).

export const LIMITS: Record<ContentField, number> = {
  'sms.body': 160,
  'email.subject': 80,
  'email.body': 2000,
}

/** The longer of the audience's longest name and the fallback, by runes. */
export function worstName(rc: RenderContext): string {
  return runeCount(rc.longest_name) > runeCount(rc.fallback) ? rc.longest_name : rc.fallback
}

function render(text: string, name: string, link: string): string {
  return text.replaceAll('{{first_name}}', name).replaceAll('{{campaign_url}}', link)
}

/**
 * A field's text as the recipient named `name` gets it, footer included; by default the
 * worst-case name, which every count is made with.
 */
export function rendered(
  field: ContentField,
  text: string,
  rc: RenderContext,
  name = worstName(rc),
): string {
  switch (field) {
    case 'sms.body':
      return render(text, name, rc.sms_link) + rc.sms_footer
    case 'email.subject':
      return render(text, name, '')
    case 'email.body':
      return render(text, name, rc.email_link) + rc.email_footer
  }
}

/** The worst-case length of a field, in runes. */
export function worstLength(field: ContentField, text: string, rc: RenderContext): number {
  return runeCount(rendered(field, text, rc))
}

/** A piece of a rendered message: the text written, or what the app adds to it. */
export interface Segment {
  kind: 'text' | 'name' | 'link' | 'footer'
  text: string
}

/**
 * A field as the recipient with the worst-case name gets it, in pieces, so the screen
 * can mark what the app adds (the name, the link, the legal footer) apart from what was
 * written (ui-taste "Primary and secondary information"). Joined, the pieces are
 * rendered(field, text, rc). While the text still streams, `partial` drops a trailing
 * placeholder that is not complete yet ("{{first_na"), so it never flashes on screen.
 * The footer is there from the start, so the box does not grow when the copy is done.
 */
export function segments(
  field: ContentField,
  text: string,
  rc: RenderContext,
  partial = false,
  name = worstName(rc),
): Segment[] {
  let source = text
  if (partial) {
    const open = source.lastIndexOf('{{')
    if (open >= 0 && source.indexOf('}}', open) < 0) {
      source = source.slice(0, open)
    }
  }
  const link = field === 'sms.body' ? rc.sms_link : field === 'email.body' ? rc.email_link : ''
  const out: Segment[] = []
  for (const piece of source.split(/(\{\{first_name\}\}|\{\{campaign_url\}\})/)) {
    if (piece === '{{first_name}}') {
      out.push({ kind: 'name', text: name })
    } else if (piece === '{{campaign_url}}') {
      out.push({ kind: 'link', text: link })
    } else if (piece !== '') {
      out.push({ kind: 'text', text: piece })
    }
  }
  const footer =
    field === 'sms.body' ? rc.sms_footer : field === 'email.body' ? rc.email_footer : ''
  if (footer !== '') {
    out.push({ kind: 'footer', text: footer })
  }
  return out
}

// SMS encoding and parts (FR-CNT-10), the same tables and rule as the backend's
// internal/content/sms.go: the default GSM-7 alphabet, then the Turkish single shift
// table, then UCS-2. Both are pinned by src/testdata/limits_vectors.json.

export type SMSEncoding = 'gsm7' | 'gsm7_turkish' | 'ucs2'

export interface SMSParts {
  encoding: SMSEncoding
  /** Septets for the GSM encodings, UTF-16 code units for UCS-2. */
  units: number
  /** How many messages it is sent as; an empty text has none. */
  parts: number
}

const GSM_BASIC =
  '@£$¥èéùìòÇ\nØø\rÅåΔ_ΦΓΛΩΠΨΣΘΞÆæßÉ !"#¤%&\'()*+,-./0123456789:;<=>?' +
  '¡ABCDEFGHIJKLMNOPQRSTUVWXYZÄÖÑÜ§¿abcdefghijklmnopqrstuvwxyzäöñüà'
const GSM_EXTENSION = '\f^{}\\[~]|€'
const TURKISH_SHIFT = GSM_EXTENSION + 'ĞİŞçğış'

function septets(text: string, shift: string): number[] | undefined {
  const costs: number[] = []
  for (const ch of text) {
    if (GSM_BASIC.includes(ch)) costs.push(1)
    else if (shift.includes(ch)) costs.push(2)
    else return undefined
  }
  return costs
}

/** The units of a single SMS and of each part of a concatenated one, per encoding. */
export const SMS_PART_UNITS: Record<SMSEncoding, { single: number; perPart: number }> = {
  gsm7: { single: 160, perPart: 153 },
  gsm7_turkish: { single: 155, perPart: 149 },
  ucs2: { single: 70, perPart: 67 },
}

// A character never straddles two parts: an escape and its character, or a surrogate
// pair, stay together, as phones split them.
function smsParts(encoding: SMSEncoding, costs: number[]): SMSParts {
  const { single, perPart } = SMS_PART_UNITS[encoding]
  const units = costs.reduce((a, b) => a + b, 0)
  let parts = 0
  if (units > 0 && units <= single) {
    parts = 1
  } else if (units > single) {
    let used = 0
    parts = 1
    for (const c of costs) {
      if (used + c > perPart) {
        parts++
        used = 0
      }
      used += c
    }
  }
  return { encoding, units, parts }
}

/** The cheapest encoding that holds every character of an SMS, and its parts. */
export function countSMS(text: string): SMSParts {
  const gsm = septets(text, GSM_EXTENSION)
  if (gsm) return smsParts('gsm7', gsm)
  const turkish = septets(text, TURKISH_SHIFT)
  if (turkish) return smsParts('gsm7_turkish', turkish)
  return smsParts(
    'ucs2',
    [...text].map((ch) => ch.length),
  )
}

// What an SMS costs and why (FR-CNT-10), said the same way for the checked copy and for
// the marketer's edit. A marketer may write a circumflex, an emoji or a typographic
// quote (FR-CNT-11); the screen names those characters, since they are the marketer's
// own, and says what the SMS would cost without them.

const graphemes = new Intl.Segmenter('tr', { granularity: 'grapheme' })

/** The characters the marketer wrote that no SMS table holds, each once, as written. */
export function outsideSMSTables(text: string): string[] {
  const own = text.replaceAll('{{first_name}}', '').replaceAll('{{campaign_url}}', '')
  const found: string[] = []
  for (const { segment } of graphemes.segment(own)) {
    if (!septets(segment, TURKISH_SHIFT) && !found.includes(segment)) {
      found.push(segment)
    }
  }
  return found
}

export interface SMSCost {
  /** How many messages the worst-case render goes out as. */
  parts: number
  encoding: SMSEncoding
  /** The worst-case length in runes, against the 160 limit. */
  length: number
  /** The marketer's characters outside the tables (outsideSMSTables). */
  outside: string[]
  /** How many messages it would be without them; parts when there are none. */
  partsWithout: number
}

/** The cost of an SMS body for the recipient with the worst-case name. */
export function smsCost(text: string, rc: RenderContext): SMSCost {
  const p = countSMS(rendered('sms.body', text, rc))
  const outside = outsideSMSTables(text)
  let partsWithout = p.parts
  if (outside.length > 0) {
    let stripped = ''
    for (const { segment } of graphemes.segment(text)) {
      stripped += outside.includes(segment) ? '' : segment
    }
    partsWithout = countSMS(rendered('sms.body', stripped, rc)).parts
  }
  return {
    parts: p.parts,
    encoding: p.encoding,
    length: worstLength('sms.body', text, rc),
    outside,
    partsWithout,
  }
}

const smsNumber = new Intl.NumberFormat('tr-TR')

/**
 * Why an SMS goes out as more than one message, in the marketer's words, one sentence
 * each; nothing when it is one. No encoding name, unit or part size (ui-taste).
 */
export function smsCostReasons(cost: SMSCost): string[] {
  if (cost.parts <= 1) {
    return []
  }
  switch (cost.encoding) {
    case 'gsm7_turkish':
      return [
        "ç, ğ, ı ve ş gibi harfler SMS'te iki karakter yer tuttuğu için metin tek SMS'e sığmıyor.",
      ]
    case 'gsm7':
      return [
        "€ ve köşeli ayraç gibi bazı işaretler SMS'te iki karakter yer tuttuğu için metin tek SMS'e sığmıyor.",
      ]
    case 'ucs2': {
      if (cost.outside.length === 0) {
        return [
          "Metinde her SMS'e daha az karakter sığdıran bir karakter olduğu için metin tek SMS'e sığmıyor.",
        ]
      }
      // The consequence first: the characters arrive as written, they only make each SMS
      // hold less (the reviewer's U10).
      const list =
        cost.outside.length === 1
          ? cost.outside[0]
          : `${cost.outside.slice(0, -1).join(', ')} ve ${cost.outside.at(-1)}`
      const reasons = [`Metindeki ${list} yüzünden her SMS'e daha az karakter sığıyor.`]
      if (cost.partsWithout < cost.parts) {
        const without = cost.outside.length === 1 ? 'Bu karakter olmadan' : 'Bunlar olmadan'
        reasons.push(`${without} ${smsNumber.format(cost.partsWithout)} SMS olarak giderdi.`)
      }
      return reasons
    }
  }
}
