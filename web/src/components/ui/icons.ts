/*
 * The few icons the app uses, copied from lucide-static 1.84.0 (icons/<name>.svg), so
 * there is no icon dependency (D-11). Each one draws in a 24x24 box with a 2px
 * currentColor stroke; UiIcon.vue renders them.
 *
 * Lucide's license, which must travel with every copy:
 *
 * ISC License
 *
 * Copyright (c) 2026 Lucide Icons and Contributors
 *
 * Permission to use, copy, modify, and/or distribute this software for any
 * purpose with or without fee is hereby granted, provided that the above
 * copyright notice and this permission notice appear in all copies.
 *
 * THE SOFTWARE IS PROVIDED "AS IS" AND THE AUTHOR DISCLAIMS ALL WARRANTIES
 * WITH REGARD TO THIS SOFTWARE INCLUDING ALL IMPLIED WARRANTIES OF
 * MERCHANTABILITY AND FITNESS. IN NO EVENT SHALL THE AUTHOR BE LIABLE FOR
 * ANY SPECIAL, DIRECT, INDIRECT, OR CONSEQUENTIAL DAMAGES OR ANY DAMAGES
 * WHATSOEVER RESULTING FROM LOSS OF USE, DATA OR PROFITS, WHETHER IN AN
 * ACTION OF CONTRACT, NEGLIGENCE OR OTHER TORTIOUS ACTION, ARISING OUT OF
 * OR IN CONNECTION WITH THE USE OR PERFORMANCE OF THIS SOFTWARE.
 */

export interface IconShape {
  readonly circles: readonly { readonly cx: number; readonly cy: number; readonly r: number }[]
  readonly paths: readonly string[]
}

export const icons = {
  sun: {
    circles: [{ cx: 12, cy: 12, r: 4 }],
    paths: [
      'M12 2v2',
      'M12 20v2',
      'm4.93 4.93 1.41 1.41',
      'm17.66 17.66 1.41 1.41',
      'M2 12h2',
      'M20 12h2',
      'm6.34 17.66-1.41 1.41',
      'm19.07 4.93-1.41 1.41',
    ],
  },
  moon: {
    circles: [],
    paths: [
      'M20.985 12.486a9 9 0 1 1-9.473-9.472c.405-.022.617.46.402.803a6 6 0 0 0 8.268 8.268c.344-.215.825-.004.803.401',
    ],
  },
  check: {
    circles: [],
    paths: ['M20 6 9 17l-5-5'],
  },
  'chevron-right': {
    circles: [],
    paths: ['m9 18 6-6-6-6'],
  },
  'circle-check': {
    circles: [{ cx: 12, cy: 12, r: 10 }],
    paths: ['m16 9-5.5 5.5L8 12'],
  },
  'triangle-alert': {
    circles: [],
    paths: [
      'm21.73 18-8-14a2 2 0 0 0-3.48 0l-8 14A2 2 0 0 0 4 21h16a2 2 0 0 0 1.73-3',
      'M12 9v4',
      'M12 17h.01',
    ],
  },
  'circle-x': {
    circles: [{ cx: 12, cy: 12, r: 10 }],
    paths: ['m15 9-6 6', 'm9 9 6 6'],
  },
  info: {
    circles: [{ cx: 12, cy: 12, r: 10 }],
    paths: ['M12 16v-4', 'M12 8h.01'],
  },
  'refresh-cw': {
    circles: [],
    paths: [
      'M3 12a9 9 0 0 1 9-9 9.75 9.75 0 0 1 6.74 2.74L21 8',
      'M21 3v5h-5',
      'M21 12a9 9 0 0 1-9 9 9.75 9.75 0 0 1-6.74-2.74L3 16',
      'M8 16H3v5',
    ],
  },
  'loader-circle': {
    circles: [],
    paths: ['M21 12a9 9 0 1 1-6.219-8.56'],
  },
} as const satisfies Record<string, IconShape>

export type IconName = keyof typeof icons
