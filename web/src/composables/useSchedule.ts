// The times of a scheduled send (B-1, D-29), always in the display zone the server
// names, never in the browser's: a marketer whose laptop is set to another zone still
// picks and reads Türkiye time. The wall time the marketer picks ("2026-12-05T09:00")
// goes to the server as typed, and the server reads it in that zone.

/** The window of a send time, as the server checks it (approve.go). */
export const MIN_LEAD_MS = 5 * 60 * 1000
export const MAX_LEAD_MS = 7 * 24 * 60 * 60 * 1000

/** The minute of a wall time, as `<input type="datetime-local">` holds it. */
export type WallTime = string

const MINUTE_MS = 60 * 1000

/** The wall time of an instant in zone, to the minute: "2026-12-05T09:00". */
export function wallTime(ms: number, zone: string): WallTime {
  const parts = new Intl.DateTimeFormat('en-CA', {
    timeZone: zone || undefined,
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    hourCycle: 'h23',
  }).formatToParts(new Date(ms))
  const part = (type: Intl.DateTimeFormatPartTypes) =>
    parts.find((p) => p.type === type)?.value ?? ''
  return `${part('year')}-${part('month')}-${part('day')}T${part('hour')}:${part('minute')}`
}

/**
 * The earliest and the latest send time at `nowMs` (the server's clock), as wall times
 * in zone: the earliest rounded up to a whole minute, the latest down. Wall times of one
 * zone compare as strings, so the screen needs no conversion back to an instant.
 */
export function sendWindow(nowMs: number, zone: string): { earliest: WallTime; latest: WallTime } {
  const earliest = Math.ceil((nowMs + MIN_LEAD_MS) / MINUTE_MS) * MINUTE_MS
  const latest = Math.floor((nowMs + MAX_LEAD_MS) / MINUTE_MS) * MINUTE_MS
  return { earliest: wallTime(earliest, zone), latest: wallTime(latest, zone) }
}

/** A suggested time: the next day at 10:00 in zone. */
export function suggestedTime(nowMs: number, zone: string): WallTime {
  return `${wallTime(nowMs + 24 * 60 * MINUTE_MS, zone).slice(0, 10)}T10:00`
}

/** A wall time in words, as the marketer reads it: "5 Aralık Cumartesi 09:00". */
export function formatWall(wall: WallTime): string {
  const [date = '', time = ''] = wall.split('T')
  const [y, m, d] = date.split('-').map(Number)
  // The calendar day alone, read in UTC, so no zone moves it.
  const day = new Intl.DateTimeFormat('tr-TR', {
    timeZone: 'UTC',
    day: 'numeric',
    month: 'long',
    weekday: 'long',
  }).format(new Date(Date.UTC(y ?? 0, (m ?? 1) - 1, d ?? 1)))
  return `${day} ${time}`
}

/**
 * A time with the locative suffix it takes when read out ("10:00'da", "15:00'te",
 * "09:30'da"): the last word read decides, the minutes', or the hour's on the hour.
 */
export function locative(time: string): string {
  const [h = 0, m = 0] = time.split(':').map(Number)
  const n = m === 0 ? h : m
  // bir iki üç dört beş altı yedi sekiz dokuz, then sıfır on yirmi otuz kırk elli.
  const UNITS = ['', 'de', 'de', 'te', 'te', 'te', 'da', 'de', 'de', 'da']
  const TENS = ['da', 'da', 'de', 'da', 'ta', 'de']
  const suffix = n % 10 !== 0 ? UNITS[n % 10] : TENS[Math.floor(n / 10)]
  return `${time}'${suffix ?? 'da'}`
}

/** A wall time as "at" in a sentence: "5 Aralık Cumartesi 09:00'da". */
export function formatWallAt(wall: WallTime): string {
  const words = formatWall(wall)
  const at = words.lastIndexOf(' ')
  return `${words.slice(0, at)} ${locative(words.slice(at + 1))}`
}

/** The zone in the marketer's words, never its id: "Türkiye saati". */
export function zoneName(zone: string): string {
  if (zone === 'Europe/Istanbul') {
    return 'Türkiye saati'
  }
  if (zone === '') {
    return 'yerel saat'
  }
  const name = new Intl.DateTimeFormat('tr-TR', { timeZone: zone, timeZoneName: 'long' })
    .formatToParts(new Date())
    .find((p) => p.type === 'timeZoneName')?.value
  return name ?? 'yerel saat'
}

/** How long until a time, in words: "2 gün 3 saat", "4 saat 20 dk", "12 dk", "40 sn". */
export function formatAhead(totalSeconds: number): string {
  const s = Math.max(0, Math.floor(totalSeconds))
  const days = Math.floor(s / 86400)
  const hours = Math.floor((s % 86400) / 3600)
  const minutes = Math.floor((s % 3600) / 60)
  if (days > 0) {
    return hours > 0 ? `${days} gün ${hours} saat` : `${days} gün`
  }
  if (hours > 0) {
    return minutes > 0 ? `${hours} saat ${minutes} dk` : `${hours} saat`
  }
  if (minutes > 0) {
    return `${minutes} dk`
  }
  return `${s} sn`
}
