import { afterEach, expect, it, vi } from 'vitest'
import { ApiUnreachableError, fetchStatus, isApiStatus } from './status'

const validBody = {
  database: 'ok',
  migrations: 'current',
  seeded_users: 5000,
  llm_provider: 'mock',
  worker: { last_beat_at: '2026-12-01T10:58:00+03:00', age_seconds: 3, stale: false },
}

function stubFetch(response: Response | Error) {
  const fetchMock = vi.fn(() =>
    response instanceof Error ? Promise.reject(response) : Promise.resolve(response),
  )
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

function jsonResponse(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

afterEach(() => {
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

// Covers: NFR-OPS-01
it('status API client rejects a body of the wrong shape', async () => {
  const wrongShapes: unknown[] = [
    null,
    'ok',
    [],
    {},
    { database: 'ok', migrations: 'current' },
    { database: 'ok', migrations: 'current', llm_provider: 'openai' },
    { database: 'up', migrations: 'current', llm_provider: 'mock' },
    { database: 'ok', migrations: 'done', llm_provider: 'mock' },
    { database: true, migrations: 'current', llm_provider: 'mock' },
    { database: 'ok', migrations: null, llm_provider: 'mock' },
    { ...validBody, seeded_users: -1 },
    { ...validBody, seeded_users: 2.5 },
    { ...validBody, seeded_users: '5000' },
    { ...validBody, worker: undefined },
    { ...validBody, worker: { stale: 'no', last_beat_at: null, age_seconds: null } },
    { ...validBody, worker: { stale: true, last_beat_at: 'gestern', age_seconds: 3 } },
    { ...validBody, worker: { stale: false, last_beat_at: null, age_seconds: -1 } },
  ]
  for (const body of wrongShapes) {
    expect(isApiStatus(body), JSON.stringify(body)).toBe(false)
    stubFetch(jsonResponse(body))
    await expect(fetchStatus()).rejects.toBeInstanceOf(ApiUnreachableError)
  }

  // A reverse proxy error page is not JSON at all.
  stubFetch(new Response('<html><body>502 Bad Gateway</body></html>', { status: 502 }))
  await expect(fetchStatus()).rejects.toBeInstanceOf(ApiUnreachableError)

  // A network-level failure.
  stubFetch(new TypeError('Failed to fetch'))
  await expect(fetchStatus()).rejects.toBeInstanceOf(ApiUnreachableError)
})

// Covers: NFR-OPS-01
it('status API client reads the body of a 503 response that has the status shape', async () => {
  const degraded = {
    database: 'unavailable',
    migrations: 'unknown',
    seeded_users: 0,
    llm_provider: 'anthropic',
    worker: null,
  }
  stubFetch(jsonResponse(degraded, 503))

  await expect(fetchStatus()).resolves.toEqual(degraded)
})

// Covers: NFR-OPS-01
it('status API client accepts a valid body that carries extra fields', async () => {
  stubFetch(jsonResponse({ ...validBody, version: '1.2.3' }))

  await expect(fetchStatus()).resolves.toMatchObject(validBody)
})

// Covers: NFR-OPS-01
it('status API client asks /api/status with a 5 second timeout signal', async () => {
  const timeout = vi.spyOn(AbortSignal, 'timeout')
  const fetchMock = stubFetch(jsonResponse(validBody))

  await fetchStatus()

  expect(timeout).toHaveBeenCalledWith(5000)
  expect(fetchMock).toHaveBeenCalledTimes(1)
  const [url, init] = fetchMock.mock.calls[0] as unknown as [string, RequestInit]
  expect(url).toBe('/api/status')
  expect(init.signal).toBeInstanceOf(AbortSignal)
})

// Covers: NFR-OPS-01
it('status API client rejects with the abort reason when the caller aborts', async () => {
  // Like the real fetch, the stub rejects with the abort reason once the signal fires.
  vi.stubGlobal('fetch', (_url: string, init: RequestInit) =>
    init.signal?.aborted
      ? Promise.reject(init.signal.reason)
      : Promise.resolve(jsonResponse(validBody)),
  )
  const controller = new AbortController()
  controller.abort(new Error('superseded'))

  const failure = await fetchStatus(controller.signal).catch((error: unknown) => error)

  expect(failure).toBeInstanceOf(Error)
  expect(failure).not.toBeInstanceOf(ApiUnreachableError)
  expect((failure as Error).message).toBe('superseded')
})
