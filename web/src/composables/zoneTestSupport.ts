// Test support for the scheduled send (B-1): the browser in another zone, so a test can
// show that no time on screen depends on it.
import { expect, vi } from 'vitest'

/** Runs `body` with the browser's zone set to Los Angeles, then restores it. */
export async function inAnotherZone(body: () => Promise<void>) {
  // Los Angeles is 8 hours behind UTC in December, Istanbul 3 hours ahead.
  vi.stubEnv('TZ', 'America/Los_Angeles')
  // The stub took: this page's own times are Los Angeles time now.
  expect(new Date('2026-12-01T12:00:00Z').getTimezoneOffset()).toBe(480)
  try {
    await body()
  } finally {
    vi.unstubAllEnvs()
  }
}
