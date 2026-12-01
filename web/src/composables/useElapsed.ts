import { onScopeDispose, shallowRef } from 'vue'

/**
 * Whole seconds since start(), ticking once a second until stop(). It reads the clock on
 * every tick rather than counting ticks, so a throttled background tab still shows the
 * right time.
 */
export function useElapsed() {
  const seconds = shallowRef(0)
  let startedAt = 0
  let timer: ReturnType<typeof setInterval> | undefined

  function stop() {
    if (timer !== undefined) {
      clearInterval(timer)
      timer = undefined
    }
  }

  function start() {
    stop()
    startedAt = Date.now()
    seconds.value = 0
    timer = setInterval(() => {
      seconds.value = Math.floor((Date.now() - startedAt) / 1000)
    }, 1000)
  }

  onScopeDispose(stop)
  return { seconds, start, stop }
}

/** Elapsed time in words, short (ui-taste "Numbers, ranges, durations"): 12 -> "12 sn", 75 -> "1 dk 15 sn". */
export function formatElapsed(totalSeconds: number): string {
  const m = Math.floor(totalSeconds / 60)
  const s = totalSeconds % 60
  if (m === 0) {
    return `${s} sn`
  }
  return s === 0 ? `${m} dk` : `${m} dk ${s} sn`
}

/**
 * How long something has lasted: 44 -> "44 sn'dir", 120 -> "2 dk'dır". The suffix follows
 * the unit as it is read out (saniyedir, dakikadır).
 */
export function formatLasting(totalSeconds: number): string {
  const d = formatElapsed(totalSeconds)
  return d.endsWith('dk') ? `${d}'dır` : `${d}'dir`
}

/** A time limit in words: 180 -> "3 dakika", 90 -> "1 dakika 30 saniye", 45 -> "45 saniye". */
export function formatLimit(totalSeconds: number): string {
  const m = Math.floor(totalSeconds / 60)
  const s = totalSeconds % 60
  if (m === 0) {
    return `${s} saniye`
  }
  return s === 0 ? `${m} dakika` : `${m} dakika ${s} saniye`
}
