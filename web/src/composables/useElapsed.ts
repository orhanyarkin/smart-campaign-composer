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

/** 75 -> "1:15". */
export function formatDuration(totalSeconds: number): string {
  const m = Math.floor(totalSeconds / 60)
  const s = totalSeconds % 60
  return `${m}:${String(s).padStart(2, '0')}`
}
