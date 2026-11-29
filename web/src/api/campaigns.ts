// Client for the campaign API (FR-BRF, FR-AUD). An error answer is the envelope
// {code, message, details}; its message is Turkish and safe to show.

export interface Campaign {
  id: string
  brief: string
  status: 'draft' | 'audience_ready' | 'content_ready' | 'approved' | 'sending' | 'completed'
  brief_revision: number
  rule: unknown
  requested_channels: string[]
  /** How long an audience run may take (LLM_STAGE_TIMEOUT). */
  audience_stage_seconds: number
}

export interface FieldInfo {
  field: string
  label: string
  ops: string[]
  description: string
}

export interface AudienceWindow {
  days: number
  /** RFC 3339 in the display zone. */
  start: string
  end: string
}

export interface Preview {
  campaign: Campaign
  /** How many answers the rule needed, 1 to 3 (FR-AUD-11). */
  attempts: number
  blocked: boolean
  unsupported_criteria: string[]
  catalog?: FieldInfo[]
  description?: { sentence: string; conditions: string[] }
  counts?: { sms: number; email: number }
  as_of?: string
  zone: string
  windows?: AudienceWindow[]
}

/** An error answer from the API, or no answer at all (status 0). */
export class ApiError extends Error {
  constructor(
    readonly status: number,
    readonly code: string,
    message: string,
    readonly details: Record<string, unknown> = {},
  ) {
    super(message)
    this.name = 'ApiError'
  }
}

async function call<T>(
  method: string,
  path: string,
  options: { body?: unknown; headers?: Record<string, string>; signal?: AbortSignal } = {},
): Promise<T> {
  const { body, headers = {}, signal } = options
  let response: Response
  try {
    response = await fetch(path, {
      method,
      headers: {
        Accept: 'application/json',
        ...(body === undefined ? {} : { 'Content-Type': 'application/json' }),
        ...headers,
      },
      body: body === undefined ? undefined : JSON.stringify(body),
      signal,
    })
  } catch (error) {
    if (signal?.aborted) {
      throw signal.reason
    }
    throw new ApiError(
      0,
      'network',
      'Sunucuya ulaşılamadı. Bağlantıyı kontrol edip yeniden deneyin.',
      {
        cause: String(error),
      },
    )
  }

  let data: unknown
  try {
    data = await response.json()
  } catch {
    throw new ApiError(
      response.status,
      'invalid_response',
      'Sunucudan beklenmeyen bir yanıt geldi.',
    )
  }
  if (!response.ok) {
    const e = (typeof data === 'object' && data !== null ? data : {}) as Record<string, unknown>
    throw new ApiError(
      response.status,
      typeof e.code === 'string' ? e.code : 'error',
      typeof e.message === 'string' ? e.message : 'Beklenmeyen bir hata oluştu.',
      typeof e.details === 'object' && e.details !== null
        ? (e.details as Record<string, unknown>)
        : {},
    )
  }
  return data as T
}

/** Creates a campaign. The key makes a repeated submission return the same campaign (A-37). */
export function createCampaign(brief: string, idempotencyKey: string): Promise<Campaign> {
  return call('POST', '/api/campaigns', {
    body: { brief },
    headers: { 'Idempotency-Key': idempotencyKey },
  })
}

export function getCampaign(id: string, signal?: AbortSignal): Promise<Campaign> {
  return call('GET', `/api/campaigns/${encodeURIComponent(id)}`, { signal })
}

/** Replaces the brief; the campaign goes back to draft and loses its rule (FR-BRF-02). */
export function updateBrief(id: string, brief: string): Promise<Campaign> {
  return call('PUT', `/api/campaigns/${encodeURIComponent(id)}/brief`, { body: { brief } })
}

/** The stored rule, described and counted again without the LLM (after a reload). */
export function showAudience(id: string, signal?: AbortSignal): Promise<Preview> {
  return call('GET', `/api/campaigns/${encodeURIComponent(id)}/audience`, { signal })
}

/** Runs the audience step. Aborting `signal` cancels the LLM call on the server too. */
export function generateAudience(id: string, signal?: AbortSignal): Promise<Preview> {
  return call('POST', `/api/campaigns/${encodeURIComponent(id)}/audience`, { signal })
}

/** Counts runes, as the API does, not UTF-16 code units. */
export function runeCount(s: string): number {
  return [...s].length
}

export const MAX_BRIEF_RUNES = 2000

/**
 * A fresh Idempotency-Key for one form submission (A-37). crypto.randomUUID exists only in
 * secure contexts (https or localhost); getRandomValues works on plain http too.
 */
export function newIdempotencyKey(): string {
  const bytes = crypto.getRandomValues(new Uint8Array(16))
  return Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('')
}
