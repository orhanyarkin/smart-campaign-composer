# Session exports

One Claude Code session per slice step, exported with `/export` as `NN-<name>.txt`. A
letter after the number (`03b`, `05c`) continues the session before it. Every file is
scrubbed with `scripts/scrub-sessions --fix`, then `--check`, before it is committed
(DEL-06).

## 07-approval: rendered from the raw transcript

Claude Code compacted this session automatically while it sat idle near its end, and
`/export` keeps only what comes after a compaction, so the export held only the last
message. The part before the compaction was therefore rendered from the session's local
raw transcript by a script. A second `/export`, taken at the end of the session, follows
it from "Conversation compacted" and covers the rest.

- Only the user's messages, Claude's messages, and the tool calls with their results
  are taken. Meta records (API requests, session owner, bridge, permission mode and the
  like) and subagent internals are left out; a subagent appears as its call and its
  result, as in `/export`.
- Like `/export`, a tool result shows its first lines and the count of the rest.
- The layout follows `/export` but may not match it exactly: line wrapping, the
  labels of some tools, and how much of a result is shown can differ.
- The raw transcript itself is not in the repo.
