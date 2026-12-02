/**
 * A sentence in pieces, so that a count stays on one line with its word ("246 kişiye"),
 * a moment stays whole ("3 Aralık Perşembe 10:00'da", B-1), and so do the zone's name
 * in brackets ("(Türkiye saati)", B-1) and "e-posta" at its hyphen (the ux-reviewer's
 * U12, slice 5; U3 and R2, B-1): a view renders each `keep` piece with
 * `white-space: nowrap`. A count's point groups thousands ("1.240 mesaj"); a point that
 * ends a sentence is not part of it, so "sınır 160. Metni" may still break between the
 * two sentences (the ux-reviewer's N1, 11b).
 */
export function pieces(line: string): { text: string; keep: boolean }[] {
  return line
    .split(
      /(\d{1,2} \p{Lu}\p{Ll}+ \p{Lu}\p{Ll}+ \d{2}:\d{2}(?:'\p{Ll}+)?|\(\p{Lu}\p{Ll}+ saati\)|\d+(?:\.\d+)*\s\S+|[Ee]-posta)/u,
    )
    .filter((t) => t !== '')
    .map((t) => ({ text: t, keep: /^(\d|\(\p{Lu}|[Ee]-posta)/u.test(t) }))
}

/** A sentence's first letter in capitals, the Turkish way ("i" becomes "İ"). */
export const capital = (s: string) => `${s.charAt(0).toLocaleUpperCase('tr')}${s.slice(1)}`
