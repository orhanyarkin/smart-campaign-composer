// Client for the campaign API (FR-BRF, FR-AUD, FR-CNT). An error answer is the envelope
// {code, message, details}; its message is Turkish and safe to show.

export interface Campaign {
  id: string
  brief: string
  status:
    | 'draft'
    | 'audience_ready'
    | 'content_ready'
    | 'approved'
    | 'sending'
    | 'completed'
    | 'cancelled'
  brief_revision: number
  rule: unknown
  requested_channels: string[]
  content: ContentCopy | null
  content_hash?: string
  /** The marketer edited the copy after it was generated (FR-CNT-11). */
  content_edited: boolean
  /** How long an audience run may take (LLM_STAGE_TIMEOUT). */
  audience_stage_seconds: number
}

/**
 * A campaign that is approved or past it, a cancelled scheduled send included: nothing
 * approved can change any more.
 */
export function isApproved(c: Pick<Campaign, 'status'>): boolean {
  return (
    c.status === 'approved' ||
    c.status === 'sending' ||
    c.status === 'completed' ||
    c.status === 'cancelled'
  )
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

export type Channel = 'sms' | 'email'
export const CHANNELS: readonly Channel[] = ['sms', 'email']

/** One count per selected channel. */
export type ChannelCounts = Partial<Record<Channel, number>>

/** The approval record (FR-APR-01). */
export interface Approval {
  id: string
  /** RFC 3339 in the display zone. */
  approved_at: string
  zone: string
  channels: Channel[]
  preview_counts: ChannelCounts
  frozen_counts: ChannelCounts
  content_hash: string
  rule_hash: string
  content: ContentCopy
  /** When the send starts, RFC 3339 in the display zone; null for a send on approval (B-1). */
  send_at: string | null
}

export interface ApproveAnswer {
  approval: Approval
  campaign: Campaign
}

/**
 * Approves the copy named by `contentHash` for `channels`, with the count of each the
 * marketer saw (FR-APR-01, FR-APR-05). With `sendAt`, the wall time the marketer typed
 * ("2026-12-05T09:00"), the send waits for that time in the display zone (B-1); without
 * it the request is the one it always was. A 409 or 422 is an ApiError whose details
 * carry what the screen needs: the current campaign, both counts, the problems, or the
 * window of send times.
 */
export function approve(
  id: string,
  contentHash: string,
  channels: Channel[],
  previewCounts: ChannelCounts,
  sendAt?: string,
): Promise<ApproveAnswer> {
  const body: Record<string, unknown> = {
    content_hash: contentHash,
    channels,
    preview_counts: previewCounts,
  }
  if (sendAt !== undefined) {
    body.send_at = sendAt
  }
  return call('POST', `/api/campaigns/${encodeURIComponent(id)}/approve`, { body })
}

/**
 * Cancels a scheduled send before the worker takes its first message (B-1). 409
 * `send_started` once it started, `not_scheduled` for a send on approval.
 */
export function cancelSend(id: string): Promise<Campaign> {
  return call('POST', `/api/campaigns/${encodeURIComponent(id)}/cancel`)
}

/** The approval of an approved campaign, for a reloaded page. */
export function getApproval(id: string, signal?: AbortSignal): Promise<Approval> {
  return call('GET', `/api/campaigns/${encodeURIComponent(id)}/approval`, { signal })
}

/** One channel's deliveries of an approved campaign, each state apart (FR-SND-09). */
export interface ChannelStats {
  channel: Channel
  /** The audience the approval froze for the channel. */
  frozen: number
  /** Waiting for the first attempt, and for another one. */
  queued: number
  retrying: number
  sending: number
  accepted: number
  failed: number
  failed_validation: number
  skipped_no_consent: number
  /** Ended without an answer that settled whether it went out (FR-SND-06). */
  unknown: number
  /** Never sent: the scheduled send was cancelled before it started (B-1). */
  cancelled: number
  /** SMS only: the parts of the accepted SMS, each counted on the text sent. */
  sms_sent?: number
  /** The campaign's accepted messages a second over the last 10 s. */
  throughput: number
  /** The 429 answers the campaign's messages got: the provider's rate limit (FR-SND-07). */
  rate_limited: number
  /** When the channel's pause after a 429 ends, while it lasts (for every campaign). */
  paused_until: string | null
  /** Other campaigns' messages the queue takes before this campaign's next one (D-26). */
  ahead: number
}

/** The worker's heartbeat (A-23): stale when older than 15 s or never written. */
export interface WorkerHeartbeat {
  last_beat_at: string | null
  age_seconds: number | null
  stale: boolean
}

export interface SendStats {
  status: Campaign['status']
  channels: ChannelStats[]
  /** The display zone of the times, which are RFC 3339 in it; a time not yet come is null. */
  zone: string
  /** The server's time of the answer: waits are counted on its clock. */
  now: string
  approved_at: string
  /** When a message was last accepted. */
  last_sent_at: string | null
  completed_at: string | null
  /**
   * When a scheduled send starts, null for a send on approval; once it has passed while
   * the status is still approved, the send is late (B-1).
   */
  send_at: string | null
  /** When the scheduled send was cancelled, null unless it was. */
  cancelled_at: string | null
  worker: WorkerHeartbeat
}

/** The send ended: completed, or cancelled before it started. Nothing changes after. */
export function isFinal(status: Campaign['status']): boolean {
  return status === 'completed' || status === 'cancelled'
}

/**
 * The dashboard's event stream (FR-OBS-01): a `stats` event with the whole send's state
 * on connect and on every change, until the send ended.
 */
export function statsStreamUrl(id: string): string {
  return `/api/campaigns/${encodeURIComponent(id)}/events`
}

/**
 * Saves the marketer's copy over the copy named by `baseHash` (FR-CNT-11). 422
 * `invalid_content` carries the problems; 409 `content_changed` the current campaign.
 */
export function editContent(id: string, baseHash: string, content: ContentCopy): Promise<Campaign> {
  return call('PUT', `/api/campaigns/${encodeURIComponent(id)}/content`, {
    body: { base_content_hash: baseHash, content },
  })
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

/** Sends a request. Not reaching the server is an ApiError with status 0. */
async function send(path: string, init: RequestInit): Promise<Response> {
  try {
    return await fetch(path, init)
  } catch (error) {
    if (init.signal?.aborted) {
      throw init.signal.reason
    }
    throw new ApiError(
      0,
      'network',
      'Sunucuya ulaşılamadı. Bağlantıyı kontrol edip yeniden deneyin.',
      { cause: String(error) },
    )
  }
}

/** The error envelope of a refused request, `{code, message, details}`, as an ApiError. */
function refused(status: number, data: unknown): ApiError {
  const e = (typeof data === 'object' && data !== null ? data : {}) as Record<string, unknown>
  return new ApiError(
    status,
    typeof e.code === 'string' ? e.code : 'error',
    typeof e.message === 'string' ? e.message : 'Beklenmeyen bir hata oluştu.',
    typeof e.details === 'object' && e.details !== null
      ? (e.details as Record<string, unknown>)
      : {},
  )
}

async function call<T>(
  method: string,
  path: string,
  options: { body?: unknown; headers?: Record<string, string>; signal?: AbortSignal } = {},
): Promise<T> {
  const { body, headers = {}, signal } = options
  const response = await send(path, {
    method,
    headers: {
      Accept: 'application/json',
      ...(body === undefined ? {} : { 'Content-Type': 'application/json' }),
      ...headers,
    },
    body: body === undefined ? undefined : JSON.stringify(body),
    signal,
  })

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
    throw refused(response.status, data)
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
  const response = await send(`/api/campaigns/${encodeURIComponent(id)}/content/generate`, {
    method: 'POST',
    headers: { Accept: 'text/event-stream' },
    signal,
  })
  if (!response.ok || !response.body) {
    throw refused(response.status, await response.json().catch(() => ({})))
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
