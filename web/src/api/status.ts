// Client for GET /api/status. The API answers 200 when everything is fine and 503
// otherwise, and the body has the same shape either way, so the HTTP status is not
// inspected: only the body decides.

export const DATABASE_STATES = ['ok', 'unavailable'] as const
export const MIGRATION_STATES = ['current', 'pending', 'unknown'] as const
export const LLM_PROVIDERS = ['mock', 'anthropic'] as const

export interface ApiStatus {
  database: (typeof DATABASE_STATES)[number]
  migrations: (typeof MIGRATION_STATES)[number]
  /** Users in the database; 0 until the migrations are current and the seed has run. */
  seeded_users: number
  llm_provider: (typeof LLM_PROVIDERS)[number]
}

export const STATUS_URL = '/api/status'
export const STATUS_TIMEOUT_MS = 5000

/** The API could not be reached, or what came back is not a status document. */
export class ApiUnreachableError extends Error {
  constructor(message: string, options?: ErrorOptions) {
    super(message, options)
    this.name = 'ApiUnreachableError'
  }
}

function isOneOf<T extends string>(allowed: readonly T[], value: unknown): value is T {
  return typeof value === 'string' && (allowed as readonly string[]).includes(value)
}

function isCount(value: unknown): value is number {
  return typeof value === 'number' && Number.isInteger(value) && value >= 0
}

/** Strict runtime check: every field present and one of the known values. */
export function isApiStatus(value: unknown): value is ApiStatus {
  if (typeof value !== 'object' || value === null || Array.isArray(value)) {
    return false
  }
  const body = value as Record<string, unknown>
  return (
    isOneOf(DATABASE_STATES, body.database) &&
    isOneOf(MIGRATION_STATES, body.migrations) &&
    isCount(body.seeded_users) &&
    isOneOf(LLM_PROVIDERS, body.llm_provider)
  )
}

/**
 * Loads the status. Rejects with ApiUnreachableError on a network failure, a timeout
 * (5 s), a body that is not JSON, or JSON of the wrong shape. Aborting through `signal`
 * rejects with the abort reason instead, so the caller can tell the two apart.
 */
export async function fetchStatus(signal?: AbortSignal): Promise<ApiStatus> {
  const timeout = AbortSignal.timeout(STATUS_TIMEOUT_MS)
  const combined = signal ? AbortSignal.any([signal, timeout]) : timeout

  let body: unknown
  try {
    const response = await fetch(STATUS_URL, {
      headers: { Accept: 'application/json' },
      signal: combined,
    })
    body = await response.json()
  } catch (error) {
    if (signal?.aborted) {
      throw signal.reason
    }
    throw new ApiUnreachableError('The status request failed.', { cause: error })
  }

  if (!isApiStatus(body)) {
    throw new ApiUnreachableError('The status response has an unexpected shape.')
  }
  return body
}
