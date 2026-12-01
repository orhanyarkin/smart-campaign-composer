import { onScopeDispose, shallowRef } from 'vue'
import {
  ApiError,
  CONTENT_FIELDS,
  startContentStream,
  type Campaign,
  type ContentCopy,
  type ContentField,
  type RenderContext,
} from '../api/campaigns'
import type { FieldProblem } from '../api/problems'
import { useElapsed } from './useElapsed'

// The content stream (FR-CNT-09): POST .../content/generate answers with server-sent
// events, which EventSource cannot read (it only GETs), so the body is read here. Per
// attempt: attempt, the deltas, and invalid for a rejected answer; then validated,
// failed or superseded. A stream that ends without one of those broke off.
//
// The streamed text is shown while it arrives and is never used: only the validated
// copy is. Whatever ends a run without copy clears the partial text, so the screen
// never shows half a message as if it were usable (the user's rule, slice 2).

export type { FieldProblem }

// The codes an answer from the server can carry; anything else is shown as `internal`.
const KNOWN = [
  'generation_failed',
  'llm_refused',
  'llm_timeout',
  'llm_unavailable',
  'llm_rejected',
  'sms_budget_too_small',
  'brief_changed',
  'audience_blocked',
  'audience_required',
  'campaign_approved',
  'network',
] as const
const KNOWN_CODES = new Set<string>(KNOWN)

/** Why a run ended without copy. `broken` is a stream that stopped without an end. */
export type FailureCode = (typeof KNOWN)[number] | 'canceled' | 'broken' | 'internal'

export type StreamState =
  | { kind: 'idle' }
  | {
      kind: 'running'
      attempt: number
      of: number
      stageSeconds: number
      renderContext: RenderContext | null
      fields: Record<ContentField, string>
      /** The last rejected answer's problems; they stay until the next attempt starts. */
      problems: FieldProblem[]
    }
  | {
      kind: 'validated'
      content: ContentCopy
      hash: string
      attempts: number
      renderContext: RenderContext | null
    }
  | {
      kind: 'failed'
      code: FailureCode
      message: string
      attempts: number
      problems: FieldProblem[]
      details: Record<string, unknown>
    }
  | { kind: 'superseded' }

function emptyFields(): Record<ContentField, string> {
  return { 'sms.body': '', 'email.subject': '', 'email.body': '' }
}

function isField(f: unknown): f is ContentField {
  return typeof f === 'string' && (CONTENT_FIELDS as readonly string[]).includes(f)
}

function problemsOf(data: Record<string, unknown>): FieldProblem[] {
  const list = Array.isArray(data.errors) ? data.errors : []
  return list
    .filter((e): e is Record<string, unknown> => typeof e === 'object' && e !== null)
    .map((e) => ({
      field: String(e.field ?? ''),
      code: String(e.code ?? ''),
      message: String(e.message ?? ''),
    }))
}

/** Splits a server-sent event stream into events, across chunk boundaries. */
async function* events(
  body: ReadableStream<Uint8Array>,
): AsyncGenerator<{ name: string; data: Record<string, unknown> }> {
  const reader = body.getReader()
  const decoder = new TextDecoder()
  let buffer = ''
  try {
    for (;;) {
      const { done, value } = await reader.read()
      buffer += decoder.decode(value, { stream: !done })
      let end: number
      while ((end = buffer.indexOf('\n\n')) >= 0) {
        const block = buffer.slice(0, end)
        buffer = buffer.slice(end + 2)
        let name = ''
        let data: Record<string, unknown> = {}
        for (const line of block.split('\n')) {
          if (line.startsWith('event: ')) {
            name = line.slice(7)
          } else if (line.startsWith('data: ')) {
            try {
              data = JSON.parse(line.slice(6)) as Record<string, unknown>
            } catch {
              data = {}
            }
          }
        }
        if (name) {
          yield { name, data }
        }
      }
      if (done) {
        return
      }
    }
  } finally {
    reader.releaseLock()
  }
}

export function useContentStream(campaignId: () => string) {
  const state = shallowRef<StreamState>({ kind: 'idle' })
  const elapsed = useElapsed()
  let controller: AbortController | undefined

  function fail(
    code: FailureCode,
    message: string,
    attempts: number,
    problems: FieldProblem[] = [],
    details: Record<string, unknown> = {},
  ) {
    state.value = { kind: 'failed', code, message, attempts, problems, details }
  }

  /** Runs one generation; on success it returns the campaign with its new copy. */
  async function start(): Promise<Campaign | undefined> {
    controller?.abort()
    const request = new AbortController()
    controller = request
    let attempts = 0
    let renderContext: RenderContext | null = null
    state.value = {
      kind: 'running',
      attempt: 1,
      of: 3,
      stageSeconds: 0,
      renderContext: null,
      fields: emptyFields(),
      problems: [],
    }
    elapsed.start()
    try {
      const body = await startContentStream(campaignId(), request.signal)
      for await (const e of events(body)) {
        const s: StreamState = state.value
        switch (e.name) {
          case 'attempt':
            attempts = Number(e.data.n) || attempts + 1
            renderContext = (e.data.render_context as RenderContext | undefined) ?? renderContext
            // A new attempt starts from empty fields: the rejected text goes.
            state.value = {
              kind: 'running',
              attempt: attempts,
              of: Number(e.data.of) || 3,
              stageSeconds: Number(e.data.stage_seconds) || 0,
              renderContext,
              fields: emptyFields(),
              problems: [],
            }
            break
          case 'delta':
            if (s.kind === 'running' && isField(e.data.field)) {
              const field = e.data.field
              state.value = {
                ...s,
                fields: { ...s.fields, [field]: s.fields[field] + String(e.data.text ?? '') },
              }
            }
            break
          case 'invalid':
            if (s.kind === 'running') {
              state.value = { ...s, problems: problemsOf(e.data) }
            }
            break
          case 'validated':
            state.value = {
              kind: 'validated',
              content: e.data.content as ContentCopy,
              hash: String(e.data.content_hash ?? ''),
              attempts: Number(e.data.attempts) || attempts,
              renderContext,
            }
            return e.data.campaign as Campaign
          case 'failed': {
            const code = String(e.data.code ?? '')
            fail(
              KNOWN_CODES.has(code) ? (code as FailureCode) : 'internal',
              String(e.data.message ?? ''),
              Number(e.data.attempts) || attempts,
              problemsOf(e.data),
            )
            return undefined
          }
          case 'superseded':
            state.value = { kind: 'superseded' }
            return undefined
        }
      }
      // The stream ended with no outcome: the connection broke. The server cancels the
      // LLM call when the connection goes, so nothing was saved.
      fail('broken', '', attempts)
    } catch (error) {
      if (request.signal.aborted) {
        fail('canceled', '', attempts)
      } else if (error instanceof ApiError) {
        fail(
          KNOWN_CODES.has(error.code) ? (error.code as FailureCode) : 'internal',
          error.message,
          attempts,
          [],
          error.details,
        )
      } else {
        // A read that failed half way is a broken connection too.
        fail('broken', '', attempts)
      }
    } finally {
      elapsed.stop()
      if (controller === request) {
        controller = undefined
      }
    }
    return undefined
  }

  /** Stops the running generation; the server cancels the LLM call (FR-CNT-09). */
  function cancel() {
    controller?.abort()
  }

  /** Forgets the last run's outcome, once the copy it saved has been edited. */
  function reset() {
    if (state.value.kind !== 'running') {
      state.value = { kind: 'idle' }
    }
  }

  onScopeDispose(cancel)
  return { state, elapsed, start, cancel, reset }
}
