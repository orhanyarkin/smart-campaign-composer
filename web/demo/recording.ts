// The README demo's recording (NFR-OPS-09, D-30), as record.ts writes it and encode.ts
// reads it: the frames of the screen, the moments the flow reached each step, and the
// LLM the stack ran on. It lives in .demo/ at the repo root, which git ignores.

export const RAW_DIR = process.env.DEMO_RAW_DIR ?? '/raw'
export const FRAMES_DIR = `${RAW_DIR}/frames`
export const RECORDING = `${RAW_DIR}/recording.json`

/** The steps of the flow, in the order record.ts reaches them. */
export type MarkName =
  | 'start'
  | 'audience:wait'
  | 'audience:done'
  | 'content:wait'
  | 'content:done'
  | 'send:start'
  | 'send:done'
  | 'end'

export interface Recording {
  recordedAt: string
  /** The stack's `llm_provider` from /api/status: "anthropic" is the real Claude API. */
  llmProvider: string
  viewport: { width: number; height: number }
  /** One JPEG per frame in FRAMES_DIR, with the time it was drawn (epoch ms). */
  frames: { file: string; t: number }[]
  /** When the flow reached each step, on the same clock as the frames. */
  marks: { name: MarkName; t: number }[]
}
