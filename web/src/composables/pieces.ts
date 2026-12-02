/**
 * A sentence in pieces, so that a count stays on one line with its word ("246 kişiye")
 * and "e-posta" is never broken at its hyphen (the ux-reviewer's U12, slice 5): a view
 * renders each `keep` piece with `white-space: nowrap`.
 */
export function pieces(line: string): { text: string; keep: boolean }[] {
  return line
    .split(/(\d[\d.]*\s\S+|[Ee]-posta)/)
    .filter((t) => t !== '')
    .map((t) => ({ text: t, keep: /^(\d|[Ee]-posta)/.test(t) }))
}
