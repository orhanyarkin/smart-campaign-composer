---
name: ui-taste
description: Visual rules and the design tokens of the Smart Campaign Composer web app (Vue 3, plain CSS, no UI library). Use before building, restyling or reviewing any view or component in web/, choosing a colour, type size, spacing, radius or motion, or judging a screenshot of the app. Covers the "Tezgah" direction the user chose, the token set that must match web/src/styles/tokens.css, the shared components, Vue motion, accessibility (NFR-A11Y-01), a don't list and a screenshot checklist.
---

# UI taste (project version, TOOL-08)

Adapted from the user's personal ui-taste skill for this app: Vue built-ins and plain CSS
instead of the React library map, no landing page or signature effect (the app has data
screens only), and the accessibility rules of NFR-A11Y-01 added. The third-party reference
screenshots of the original are not copied here.

## North star
A marketer writes a brief and walks a campaign through five steps: brief, audience,
content, approval, send. Every screen should feel like that walk, and be calm enough to be
trusted. The sentence the marketer has to approve (the audience rule in plain Turkish, the
copy) is the main thing on the page; numbers support it and line up.

## How to use this
1. Read this file before any change under `web/src`. Use the tokens and the components in
   `web/src/components/ui/`; never a literal value (the vitest
   `styles use only design tokens outside tokens.css` fails on one).
2. Build the screen flat and correct first: hierarchy, alignment, every state (loading,
   empty, error, blocked).
3. Add motion only where it explains a change.
4. Take screenshots in both themes, 1440x900 and 390x844, from a throwaway Playwright
   script run in the e2e image against `docker compose up` (never in `web/e2e`). Score them
   against the checklist below and fix every fail in items 1-9.

## The direction: "Tezgah" (the user's choice, D-11)
- **Flow on top.** `UiSteps` shows the five steps as progress, not tabs: finished steps
  link back, the current one carries the accent, later ones are muted and closed.
- **Two columns, the brief on the left.** From the audience step on, a narrow reference
  column on the left holds the brief (from the content step on, also a short audience
  summary); the wide column on the right holds the current step's work. The content
  step stacks SMS above email. On a phone the columns stack, brief first (D-11).
- **No cards.** Space and hierarchy separate the parts; a hairline only where a list needs
  rows. The only framed things are inputs, buttons and a blocking `UiBanner`. One
  exception (the user's decision, slice 2): the box around the text that will be sent,
  the SMS and the email in the content step, which marks exactly what goes out and
  becomes the edit field in slice 4.
- **The sentence leads.** The plain-Turkish rule is `.t-lead`, the largest text in its
  column after the page title. Then the checkable conditions, then the counts.
- **Numbers are moderate.** `UiFigure` rows: name left, tabular count right, at
  `--font-size-figure`. A giant metric is a template look and would bury the rule.
- **One accent, used little.** Cobalt only for the current step, the primary action, the
  focus ring and links. Info shares its hue. Colour otherwise means status.
- **Status is a word.** `UiStatus`: an icon and a word in the status colour, no pill, no
  row of coloured badges.
- **Graphite, not navy.** Neutrals have chroma 0.003; dark is re-balanced, not inverted.

## Tokens (must match `web/src/styles/tokens.css`)
`test_ui_taste_skill_tokens_match_web_tokens` compares every custom property below with
`tokens.css`, by selector. Change both together.

```css
:root {
  --page: oklch(0.982 0.002 250);
  --surface: oklch(0.995 0.001 250);
  --surface-2: oklch(0.955 0.003 250);
  --border: oklch(0.9 0.003 250);
  --border-strong: oklch(0.6 0.004 250);
  --text: oklch(0.2 0.004 250);
  --text-muted: oklch(0.49 0.005 250);
  --fg-decorative: oklch(0.7 0.004 250);
  --primary: oklch(0.5 0.17 262);
  --primary-fg: oklch(0.985 0.002 262);
  --ring: oklch(0.5 0.17 262);
  --success: oklch(0.48 0.11 155);
  --warning: oklch(0.52 0.1 70);
  --danger: oklch(0.5 0.17 27);
  --info: oklch(0.5 0.17 262);
  --tint: 10%;
  --primary-hover: color-mix(in oklab, var(--primary) 85%, var(--text));
  --warning-tint: color-mix(in oklab, var(--warning) var(--tint), var(--surface));
  --danger-tint: color-mix(in oklab, var(--danger) var(--tint), var(--surface));
  --info-tint: color-mix(in oklab, var(--info) var(--tint), var(--surface));
  --warning-edge: color-mix(in oklab, var(--warning) 30%, transparent);
  --danger-edge: color-mix(in oklab, var(--danger) 30%, transparent);
  --info-edge: color-mix(in oklab, var(--info) 30%, transparent);
  --font-sans: 'Geist Variable', ui-sans-serif, system-ui, sans-serif;
  --font-mono: ui-monospace, 'SFMono-Regular', Menlo, Consolas, monospace;
  --font-size-h1: 1.75rem;
  --font-size-lead: 1.25rem;
  --font-size-figure: 1.125rem;
  --font-size-h2: 1rem;
  --font-size-body: 1rem;
  --font-size-sm: 0.875rem;
  --font-size-label: 0.8125rem;
  --line-height-tight: 1.2;
  --line-height-snug: 1.4;
  --line-height-body: 1.6;
  --font-weight-regular: 400;
  --font-weight-medium: 500;
  --font-weight-semibold: 600;
  --letter-spacing-tight: -0.015em;
  --measure: 65ch;
  --space-1: 4px;
  --space-2: 8px;
  --space-3: 12px;
  --space-4: 16px;
  --space-6: 24px;
  --space-8: 32px;
  --space-12: 48px;
  --space-16: 64px;
  --layout-max: 72rem;
  --label-width: 10rem;
  --radius-sm: 6px;
  --radius-md: 8px;
  --radius-pill: 9999px;
  --border-width: 1px;
  --ring-width: 2px;
  --ring-offset: 2px;
  --control-height: 40px;
  --icon-size: 16px;
  --dur-fast: 120ms;
  --dur-base: 200ms;
  --dur-moderate: 300ms;
  --ease-out: cubic-bezier(0, 0, 0.2, 1);
  --ease-in: cubic-bezier(0.4, 0, 1, 1);
  --ease-in-out: cubic-bezier(0.4, 0, 0.2, 1);
}

:root[data-theme='dark'] {
  --page: oklch(0.175 0.003 250);
  --surface: oklch(0.21 0.003 250);
  --surface-2: oklch(0.24 0.003 250);
  --border: oklch(0.3 0.003 250);
  --border-strong: oklch(0.58 0.004 250);
  --text: oklch(0.95 0.002 250);
  --text-muted: oklch(0.72 0.004 250);
  --fg-decorative: oklch(0.5 0.004 250);
  --primary: oklch(0.72 0.13 262);
  --primary-fg: oklch(0.17 0.02 262);
  --ring: oklch(0.72 0.13 262);
  --success: oklch(0.76 0.12 155);
  --warning: oklch(0.8 0.11 80);
  --danger: oklch(0.72 0.14 25);
  --info: oklch(0.72 0.13 262);
  --tint: 16%;
}

@media (prefers-reduced-motion: reduce) {
  :root {
    --dur-fast: 0ms;
    --dur-base: 0ms;
    --dur-moderate: 0ms;
  }
}
```

- Mix tints in `oklab`, never `oklch`, which drags the hue towards the neutral.
- Every colour must stay in the sRGB gamut, and every pair in use meets WCAG 2.2 AA in both
  themes (`token colour pairs meet WCAG AA contrast in both themes`); add a pair to that
  test when a component puts a token on a new surface.
- Type classes in `base.css`: `.t-h1`, `.t-h2`, `.t-lead`, `.t-body`, `.t-sm`, `.t-label`,
  `.t-muted`, `.t-num` (tabular figures), `.t-mono`. No uppercase overline labels.

## Components (`web/src/components/ui/`)
`UiButton` (primary, secondary, ghost), `UiField` (label, hint, error, counter slot),
`UiSection` (a titled region, no frame), `UiFigure` (a count row inside a `<dl>`),
`UiStatus`, `UiBanner` (blocking messages only), `UiSteps`, `UiIcon` (lucide shapes copied
into `icons.ts`, with their ISC notice), `ThemeToggle`. Views compose them and do not
restyle them; a new need becomes a component here first.

## Motion (Vue)
- Use CSS transitions on `transform`, `opacity` and colour, with `--dur-*` and `--ease-*`.
- Use `<Transition>` for enter/leave of a block that changes state (a result arriving, a
  banner appearing). Nothing animates on load for its own sake.
- Under `prefers-reduced-motion: reduce` every duration token is 0, so the end state must
  be the real state.

## Accessibility (NFR-A11Y-01)
- Every step works from the keyboard, in visual order. Native `button`, `a` and form
  controls; no click handlers on `div`.
- Focus is always visible: the `:focus-visible` ring in `base.css`. Never remove it.
- Live changes are announced with `aria-live="polite"`: state changes (attempt started,
  validated, failed), never every streamed character; the dashboard at most every 5 s.
- Every control has a name: a `<label>`, visible text, or visually hidden text.
- Status is never colour alone: always an icon and a word.
- Toggles use `aria-pressed`; the current step uses `aria-current="step"`.

## Don't
- Cards around every part, a header bar on every section, or a shadow on every box.
- A row of coloured pill badges; an uppercase letter-spaced overline used as decoration.
- A giant metric that outweighs the sentence the marketer must approve.
- Dark navy with a bright accent; a second accent hue; saturated colour on large areas.
- Purple-to-blue gradients, glass, emoji as icons, everything centred.
- A coloured bar on the side of a callout.
- Em dashes or en dashes in UI copy: use a comma, a period or "ile ... arası".
- Filler labels and generic copy; animation with no reason.

## Data UI rules
- Tabular figures on every number; numeric columns right-aligned.
- Counts are formatted for tr-TR and carry their unit and their condition ("izinli,
  telefonu kayıtlı"), and say when they were counted.
- Loading keeps the final layout; empty and blocked states say what will appear and the
  one action that fills them.

## Screenshot checklist
Score pass or fail, with the fix for every fail. Do not ship with a fail in 1-9.
1. Hierarchy: is the sentence to approve the first thing read?
2. Flow: can you tell which step this is and what comes next?
3. Generic check: anything from the Don't list?
4. Spacing rhythm: outer > inner; no off-scale value?
5. Alignment: columns, labels and numbers on the grid; numbers right-aligned and tabular?
6. Type: one family; real scale contrast; body within the measure?
7. Colour: one accent, used little; statuses only as information?
8. Contrast and focus: text ≥ 4.5:1, controls and ring ≥ 3:1, ring visible on every control?
9. States: hover, focus, loading, empty, error and blocked all designed?
10. Dark theme: graphite and re-balanced, no glowing surfaces?
11. Phone: at 390x844 the title, the step and the primary action are reachable without
    sideways scrolling of the page?

## Library map
| Job | Use | Version, licence |
|---|---|---|
| Motion | CSS transitions and Vue `<Transition>` | built in |
| Font | `@fontsource-variable/geist`, self-hosted | 5.3.0, OFL-1.1 |
| Icons | lucide shapes copied into `icons.ts` | lucide-static 1.84.0, ISC |
| Components | our own, no UI library (D-11) | |

## Sources
- The user's personal ui-taste skill (rules, tokens method, checklist), adapted.
- OKLab and its sRGB matrices: Björn Ottosson, https://bottosson.github.io/posts/oklab/
  (checked 2026-11-29).
- Contrast: WCAG 2.2, Success Criteria 1.4.3 and 1.4.11.
