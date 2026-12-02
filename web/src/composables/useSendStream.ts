import { onScopeDispose, shallowRef } from 'vue'
import { isFinal, statsStreamUrl, type SendStats } from '../api/campaigns'

// The dashboard's event stream (FR-OBS-01, D-26). GET .../events sends the send's whole
// state on connect and on every change, within a second, and ends after the last state
// (completed, or cancelled before the start); the page then closes it, so the browser
// does not connect again.
//
// A stream that breaks: EventSource connects again by itself after a dropped connection
// (the server also ends each stream after 10 minutes), but not after an error answer such
// as a 503, so the page opens a new one then. A break shorter than GRACE_MS is not shown;
// a longer one says that the state cannot be read, while the last numbers stay.

/** The wait before the page opens a stream again after the browser gave up on one. */
const RECONNECT_MS = 2000
/** How long a break may last before the page says the state cannot be read. */
const GRACE_MS = 3000

export function useSendStream(campaignId: string) {
  const stats = shallowRef<SendStats | null>(null)
  const unreachable = shallowRef(false)
  /** When the last state came, and since when none could (this page's clock). */
  const receivedAt = shallowRef(0)
  const failingSince = shallowRef(0)
  /** The server's clock minus this page's, from the last state. */
  let skew = 0

  let source: EventSource | undefined
  let reopen: ReturnType<typeof setTimeout> | undefined
  let grace: ReturnType<typeof setTimeout> | undefined
  let done = false

  function open() {
    source = new EventSource(statsStreamUrl(campaignId))
    source.addEventListener('stats', (event) => {
      const next = JSON.parse((event as MessageEvent<string>).data) as SendStats
      stats.value = next
      receivedAt.value = Date.now()
      skew = Date.parse(next.now) - receivedAt.value
      clearTimeout(grace)
      grace = undefined
      unreachable.value = false
      if (isFinal(next.status)) {
        // The last state: the server ends the stream, and nothing is asked again.
        stop()
      }
    })
    source.addEventListener('error', () => {
      if (done) {
        return
      }
      if (grace === undefined && !unreachable.value) {
        failingSince.value = Date.now()
        grace = setTimeout(() => {
          unreachable.value = true
        }, GRACE_MS)
      }
      if (source?.readyState === EventSource.CLOSED) {
        source.close()
        reopen = setTimeout(open, RECONNECT_MS)
      }
    })
  }

  function stop() {
    done = true
    source?.close()
    clearTimeout(reopen)
    clearTimeout(grace)
  }

  open()
  onScopeDispose(stop)

  return {
    stats,
    unreachable,
    receivedAt,
    failingSince,
    /** The server's clock minus this page's, from the last state. */
    skew: () => skew,
  }
}
