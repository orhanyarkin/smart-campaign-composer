import { expect, it } from 'vitest'
import { formatWallAt, locative, sendWindow, wallTime } from './useSchedule'
import { inAnotherZone } from './zoneTestSupport'

// Covers: B-1
// The suffix follows the last word read out: the minutes', or the hour's on the hour
// (the slice-reviewer's m5: the screens only reached "'da").
it('locative gives each time the suffix it takes when read out', () => {
  const cases: Record<string, string> = {
    '00:00': "00:00'da", // sıfır
    '02:00': "02:00'de", // iki
    '04:00': "04:00'te", // dört
    '10:00': "10:00'da", // on
    '12:00': "12:00'de", // on iki
    '13:00': "13:00'te", // on üç
    '15:00': "15:00'te", // on beş
    '16:00': "16:00'da", // on altı
    '18:00': "18:00'de", // on sekiz
    '19:00': "19:00'da", // on dokuz
    '20:00': "20:00'de", // yirmi
    '21:00': "21:00'de", // yirmi bir
    '23:00': "23:00'te", // yirmi üç
    '07:01': "07:01'de", // bir
    '23:03': "23:03'te", // üç
    '08:05': "08:05'te", // beş
    '06:07': "06:07'de", // yedi
    '19:09': "19:09'da", // dokuz
    '13:20': "13:20'de", // yirmi
    '09:30': "09:30'da", // otuz
    '14:40': "14:40'ta", // kırk
    '11:50': "11:50'de", // elli
  }
  for (const [time, want] of Object.entries(cases)) {
    expect(locative(time)).toBe(want)
  }
  expect(formatWallAt('2026-12-03T15:00')).toBe("3 Aralık Perşembe 15:00'te")
})

// Covers: B-1
// The window and the wall time come from the server's zone, never the browser's, with the
// earliest rounded up to a whole minute and the latest down.
it('sendWindow counts the window in the display zone, to the minute', async () => {
  await inAnotherZone(async () => {
    // 14:05:30 in Istanbul.
    const now = Date.parse('2026-11-30T11:05:30Z')
    expect(wallTime(now, 'Europe/Istanbul')).toBe('2026-11-30T14:05')
    expect(sendWindow(now, 'Europe/Istanbul')).toEqual({
      earliest: '2026-11-30T14:11',
      latest: '2026-12-07T14:05',
    })
  })
})
