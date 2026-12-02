// Makes the README demo GIF (NFR-OPS-09, D-30) from the last recording of record.ts,
// with no LLM call: `make demo-gif` runs it alone. The waits for Claude and the send are
// shortened. Everything else plays at the speed it was recorded: the typing, the clicks,
// the reading pauses. ffmpeg draws each frame for as long as it lasted on screen,
// divided by its part's speed, makes one palette for the whole GIF, and keeps only what
// changed from one frame to the next. gifsicle then packs it.
import { execFileSync } from 'node:child_process'
import { copyFileSync, readFileSync, statSync, writeFileSync } from 'node:fs'
import { RAW_DIR, RECORDING, type MarkName, type Recording } from './recording.ts'

const OUT = process.env.DEMO_OUT ?? '/out/demo.gif'
const WIDTH = 960
const FPS = 12
// The budget (NFR-OPS-09): small enough to open at once on the README.
const MAX_BYTES = 5_000_000
const MIN_SECONDS = 30
const MAX_SECONDS = 60

// The parts that are shortened, each starting at its mark and ending at the next one,
// and the longest each may last in the GIF, in seconds. A part already shorter plays at
// its own speed, never slower.
const LIMITS: Partial<Record<MarkName, number>> = {
  // Claude draws the audience rule.
  'audience:wait': 2.5,
  // Claude writes the copy, which streams in field by field.
  'content:wait': 9,
  // The send, on the live dashboard.
  'send:start': 9,
}

const recording = JSON.parse(readFileSync(RECORDING, 'utf8')) as Recording
const { frames, marks } = recording
const end = marks.at(-1)!.t

// The parts of the timeline: before the first mark, if the first frame came earlier,
// then from each mark to the next.
const origin = Math.min(frames[0]!.t, marks[0]!.t)
const parts = [
  { name: 'before start', from: origin, to: marks[0]!.t, speed: 1 },
  ...marks.slice(0, -1).map((m, i) => {
    const to = marks[i + 1]!.t
    const limit = LIMITS[m.name]
    const seconds = (to - m.t) / 1000
    return { name: m.name, from: m.t, to, speed: limit ? Math.max(1, seconds / limit) : 1 }
  }),
]

/** Where a moment of the recording falls in the GIF, in seconds. */
function gifTime(t: number): number {
  let out = 0
  for (const p of parts) {
    if (t <= p.from) break
    out += (Math.min(t, p.to) - p.from) / p.speed / 1000
  }
  return out
}

// The concat demuxer's list: each frame and how long it stays, then the last frame once
// more, as the demuxer needs, held until the end mark.
const lines: string[] = []
frames.forEach((f, i) => {
  const next = i + 1 < frames.length ? frames[i + 1]!.t : end
  const duration = gifTime(Math.min(next, end)) - gifTime(f.t)
  if (duration > 0) {
    lines.push(`file 'frames/${f.file}'`, `duration ${duration.toFixed(4)}`)
  }
})
lines.push(`file 'frames/${frames.at(-1)!.file}'`)
writeFileSync(`${RAW_DIR}/frames.txt`, `${lines.join('\n')}\n`)

const rawGif = `${RAW_DIR}/ffmpeg.gif`
const gif = `${RAW_DIR}/demo.gif`
execFileSync(
  'ffmpeg',
  [
    '-v',
    'error',
    '-y',
    '-f',
    'concat',
    '-safe',
    '0',
    '-i',
    `${RAW_DIR}/frames.txt`,
    '-vf',
    [
      `fps=${FPS}`,
      `scale=${WIDTH}:-2:flags=lanczos`,
      'split[a][b]',
      '[a]palettegen=max_colors=128:stats_mode=diff[p]',
      '[b][p]paletteuse=dither=none:diff_mode=rectangle',
    ].join(','),
    '-loop',
    '0',
    rawGif,
  ],
  { stdio: 'inherit' },
)
execFileSync('gifsicle', ['-O3', rawGif, '-o', gif], { stdio: 'inherit' })

const seconds = gifTime(end)
const bytes = statSync(gif).size
for (const p of parts.filter((p) => p.to - p.from >= 50)) {
  const recorded = (p.to - p.from) / 1000
  console.log(
    `demo: ${p.name.padEnd(15)} ${recorded.toFixed(1).padStart(5)} s recorded, ${p.speed.toFixed(1)}x`,
  )
}
console.log(`demo: the stack's LLM was ${recording.llmProvider}, recorded ${recording.recordedAt}`)
console.log(`demo: ${seconds.toFixed(1)} s, ${(bytes / 1e6).toFixed(2)} MB, ${WIDTH} px wide`)

const problems = [
  ...(bytes > MAX_BYTES ? [`over the ${MAX_BYTES / 1e6} MB budget`] : []),
  ...(seconds < MIN_SECONDS || seconds > MAX_SECONDS
    ? [`not ${MIN_SECONDS} to ${MAX_SECONDS} s long`]
    : []),
]
if (problems.length > 0) {
  console.error(`demo: the GIF is ${problems.join(' and ')}: it stays in .demo/demo.gif`)
  process.exit(1)
}
copyFileSync(gif, OUT)
console.log(`demo: wrote docs/media/demo.gif`)
