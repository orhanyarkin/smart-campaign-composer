// Client for the campaign API (FR-BRF, FR-AUD, FR-CNT). An error answer is the envelope
// {code, message, details}; its message is Turkish and safe to show.

export interface Campaign {
  id: string
  brief: string
  status: 'draft' | 'audience_ready' | 'content_ready' | 'approved' | 'sending' | 'completed'
  brief_revision: number
  rule: unknown
  requested_channels: string[]
  content: ContentCopy | null
  content_hash?: string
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

/** One set of copy (FR-CNT-01). Bodies may hold {{first_name}} and {{campaign_url}}. */
export interface ContentCopy {
  sms: { body: string }
  email: { subject: string; body: string }
}

/** The field paths, in the order they stream (FR-CNT-09). */
export const CONTENT_FIELDS = ['sms.body', 'email.subject', 'email.body'] as const
export type ContentField = (typeof CONTENT_FIELDS)[number]

export function fieldText(c: ContentCopy, field: ContentField): string {
  switch (field) {
    case 'sms.body':
      return c.sms.body
    case 'email.subject':
      return c.email.subject
    case 'email.body':
      return c.email.body
  }
}

/** What the worst-case counters count with (FR-CNT-03, FR-CNT-09). */
export interface RenderContext {
  longest_name: string
  fallback: string
  sms_link: string
  email_link: string
  /** As appended: the SMS footer starts with its newline. */
  sms_footer: string
  email_footer: string
}

export interface ContentView {
  content: ContentCopy | null
  content_hash?: string
  render_context: RenderContext
  stage_seconds: number
}

/** The stored copy and its render context, without the LLM (after a reload). */
export function getContent(id: string, signal?: AbortSignal): Promise<ContentView> {
  return call('GET', `/api/campaigns/${encodeURIComponent(id)}/content`, { signal })
}

/**
 * Starts a content generation and returns the open event stream. What the server
 * refuses before the LLM (no audience, a blocked one, an SMS budget too small) is an
 * ApiError. Aborting `signal` closes the stream, which cancels the LLM call.
 */
export async function startContentStream(
  id: string,
  signal: AbortSignal,
): Promise<ReadableStream<Uint8Array>> {
  let response: Response
  try {
    response = await fetch(`/api/campaigns/${encodeURIComponent(id)}/content/generate`, {
      method: 'POST',
      headers: { Accept: 'text/event-stream' },
      signal,
    })
  } catch (error) {
    if (signal.aborted) {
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
  if (!response.ok || !response.body) {
    const e = (await response.json().catch(() => ({}))) as Record<string, unknown>
    throw new ApiError(
      response.status,
      typeof e.code === 'string' ? e.code : 'error',
      typeof e.message === 'string' ? e.message : 'Beklenmeyen bir hata oluştu.',
      typeof e.details === 'object' && e.details !== null
        ? (e.details as Record<string, unknown>)
        : {},
    )
  }
  return response.body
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
