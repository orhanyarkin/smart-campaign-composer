import { expect, it } from 'vitest'
import { formatLasting } from './useElapsed'

// Covers: B-1, FR-OBS-01
// A silence at the precision that matters, with the suffix of its last unit: seconds
// under 5 minutes, minutes up to an hour, then hours and days (the ux-reviewer's N4, the
// slice-reviewer's m5). The dashboard's "Durdu" and the status page read it too.
it('formatLasting reads a silence at the precision that matters', () => {
  const cases: [number, string][] = [
    [44, "44 sn'dir"],
    [120, "2 dk'dır"],
    [125, "2 dk 5 sn'dir"],
    [299, "4 dk 59 sn'dir"],
    [300, "5 dk'dır"],
    [3599, "59 dk'dır"],
    [3600, '1 saattir'],
    [5400, "1 saat 30 dk'dır"],
    [86399, "23 saat 59 dk'dır"],
    [90000, '1 gündür'],
  ]
  for (const [seconds, want] of cases) {
    expect(formatLasting(seconds)).toBe(want)
  }
})
