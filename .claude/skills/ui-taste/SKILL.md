---
name: ui-taste
description: Visual and writing rules and the design tokens of the Smart Campaign Composer web app (Vue 3, plain CSS, no UI library). Use before building, restyling or reviewing any view or component in web/, writing any text the marketer reads (labels, statuses, errors, hints), choosing a colour, type size, spacing, radius or motion, or judging a screenshot of the app. Covers the "Tezgah" direction the user chose, writing for the marketer (one reader per text, no internal words, punctuation, one name per thing), primary and secondary information, hierarchy, spacing and alignment, the token set that must match web/src/styles/tokens.css, the shared components, Vue motion, accessibility (NFR-A11Y-01), a don't list, a screenshot checklist and the ux-reviewer step.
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
4. Take screenshots of every state (loading, running, empty, error, blocked, done) in
   both themes, 1440x900 and 390x844, the phone at twice the pixel density so a 2 px
   misalignment shows, from a throwaway Playwright script run in the e2e image against
   `docker compose up` (never in `web/e2e`). Score them against the checklist below and
   fix every fail in items 1-14.
5. Write a manifest (one line per state: how it was reached, and its files) and give it
   with the screenshots to the `ux-reviewer` agent (TOOL-11). Fix its findings or write
   down why one stays. A finding marked "no rule yet" means this file needs a rule: add
   it.

## The direction: "Tezgah" (the user's choice, D-11)
- **Flow on top.** `UiSteps` shows the five steps as progress, not tabs: finished steps
  link back, the current one carries the accent, later ones are muted and closed.
- **Two columns, the brief on the left.** From the audience step on, a narrow reference
  column on the left holds the brief (from the content step on, also a short audience
  summary); the wide column on the right holds the current step's work. The content
  step stacks SMS above email. On a phone the columns stack, brief first, but the
  reference is compact: the brief in two lines with "Tamamını göster", the audience as
  its counts alone, so the work starts on the first screen (D-11).
- **The page title names the step.** The `h1` is the step ("Kitle", "Mesajlar"),
  above both columns; the work column has no second heading that repeats it.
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
  --count-width: 4rem;
  --count-label-width: 13rem;
  --datetime-width: 16rem;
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
  --dur-pulse: 1200ms;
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
    --dur-pulse: 0ms;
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
`UiButton` (primary, secondary, ghost, and link for a quiet action inside text or a
reference label), `UiField` (label, hint, error, counter slot; text, or a
`datetime-local` with `min` and `max`), `UiSection` (a titled
region, no frame; `quiet` for the reference column), `UiFigure` (a count row inside a
`<dl>`), `UiStatus`, `UiBanner` (blocking messages and warnings before a destructive
action only), `UiDetails` ("Ayrıntılar": secondary information, closed by default),
`UiSteps`, `UiIcon` (lucide shapes copied into `icons.ts`, with their ISC notice),
`ThemeToggle`, `UiSkeleton` (a placeholder in the shape of what loads, see "Waiting"),
`UiSegmented` (toggle buttons with `aria-pressed` for one choice of what is shown, such
as the recipient a message is rendered for), `UiCheckbox` (a checkbox row with a
figure on the right, such as a channel and its count), `UiRadioGroup` (radio rows for one
choice of what happens, such as when a send starts: a decision, not a view switch), and
`UiCountTable` (counts side by side, a row per count and a column per subject, such as a
send's counts per channel).
`UiFigure quiet` is a row that qualifies a result above it. Views compose them and do not restyle them; a new need becomes a
component here first.

## Motion (Vue)
- Use CSS transitions on `transform`, `opacity` and colour, with `--dur-*` and `--ease-*`.
- Use `<Transition>` for enter/leave of a block that changes state (a result arriving, a
  banner appearing). Nothing animates on load for its own sake.
- Under `prefers-reduced-motion: reduce` every duration token is 0, so the end state must
  be the real state.

## Waiting
The user's rule for slice 4: waits may move a little, empty places show a skeleton, and
nothing looks like a template (2026-11-30).
- **A place whose content is loading shows `UiSkeleton`** in that content's shape: text
  lines, or the framed box of a message. The page keeps its final layout, and nothing
  below jumps when the content arrives. Its `label` says once, to screen readers, what is
  loading.
- **The one repeating motion is the skeleton's pulse**: opacity only, `--dur-pulse`,
  ease-in-out, back and forth. No shimmer sweep, gradient, glow or spinner on a page.
  Under reduced motion it stands still.
- **A button that sends a request says what it is doing** ("Kaydediliyor…",
  "Onaylanıyor…") and is disabled until the answer; the rest of the screen stays as it
  is.
- **A result that arrives may fade in** with `<Transition>` and `--dur-base`, when it
  replaces what the marketer was looking at; nothing animates for its own sake.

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
- A semicolon, or a colon that chains two clauses, inside a sentence of UI copy (the
  user's rule, 2026-12-02: it reads as AI-written): write two short sentences, or join
  them with a plain word ("için", "ama", "ve"). This holds for the Turkish `message` of
  an API error too. A check over the source keeps the semicolon out (FR-UI-03: vitest
  `UI copy has no semicolon inside a sentence` and Go
  `TestCopy_APIMessagesHaveNoSemicolonInsideASentence`); the colon is left to review.
- Filler labels and generic copy; animation with no reason.
- Red for something the marketer does not have to fix.
- The same text twice on one screen (a template and its preview, a heading and a title
  that repeat each other).
- A shimmer or gradient sweeping over a skeleton; a spinner where the layout is known;
  "Yükleniyor…" text standing in for content whose shape is known.

## Data UI rules
- Tabular figures on every number; numeric columns right-aligned.
- Counts are formatted for tr-TR and carry their unit and their condition ("izinli,
  telefonu kayıtlı"), and say when they were counted.
- Loading keeps the final layout; empty and blocked states say what will appear and the
  one action that fills them. Text that streams in fills a box whose height is set from
  the start, so nothing below it jumps.

## Writing for the marketer
Every word on the screen is read by the marketer: they know campaigns, customers, brand
voice and what an SMS costs, not encodings, APIs or prompts (the user's rule after slice
2, when a tester did not understand the screens).
- **One reader per text.** Text written for someone else never reaches the screen: the
  repair notes the backend sends the model, log text, error codes, field paths, time
  zone ids. When the backend must tell both, it sends a code and the screen words it
  (D-21). The model's own words never reach it either.
- **Say what it means for them.** A number carries the meaning they care about: "2 SMS
  olarak gidecek", not "2 SMS parçası: Türkçe GSM-7 ile 156 birim". A number that
  looks fine but is not (152 of 160 characters, sent as two messages) is a lie; lead
  with what it costs. A number measured on one recipient says whom, in the same
  sentence ("En uzun isimle 2 SMS olarak gidecek."), and never claims more than was
  measured (no total the check did not count).
- **No internal words** on screen, details included: backend, API, model, prompt,
  JSON, validator, şablon, değişken, encoding names (GSM-7, Unicode, UCS-2), birim,
  parça, "Deneme 1/3", "0:01 / 3:00", stage, token, a zone id such as
  "Europe/Istanbul", or `{{first_name}}` anywhere but an edit field.
- **No model or assistant name** (the user's rule after slice 2). The model is chosen
  in the configuration, and the marketer does not need to know which one wrote the
  copy: no "Claude", no model id, and no invented assistant name. Status lines have no
  subject ("Kitle çıkarılıyor", "Mesajlar yazılıyor", "Mesajlar yeniden yazılıyor");
  an error that comes from outside the app says so plainly ("Yapay zekâ hizmetine
  ulaşılamadı."). What AI wrote carries one plain label per section, "Yapay zekâ ile
  hazırlandı", and no more, beside the heading of what it labels (`ContentOrigin` next
  to the title, `UiSection`'s `meta` slot), never next to a control, where it reads as
  the control's label (the user's point, 2026-11-30).
- **Only what they can act on, as an error.** A problem the app fixes by itself, such
  as a rejected answer being rewritten, is told as progress, in the info tone, never in
  red. An error says what happened, whether anything was saved or sent, and the one
  thing to do next.
- **An error only someone else can fix** (a setting of the app, such as `llm_rejected`)
  calls itself a technical problem, so the marketer does not change their own input
  (editing the brief would clear the audience and meet the same error), says what
  stayed as it was, as every failure does, and says whom to tell. It has no primary action; a retry for after the fix stays secondary,
  and no sentence beside it says that the button is useless. It stays red like every
  failed step: the warning tone is for work that waits or stalled and may go on by
  itself, such as a send whose worker stopped (slice 8, the ux-reviewer's U1, U2 and
  U4, the user's wording "Teknik bir sorun oluştu. Teknik ekibe haber verin.").
- **Sentences end with punctuation.** Every sentence ends with a period (or a question
  mark): errors, warnings, hints, notes, banner titles and list items that are
  sentences. Labels, headings, buttons, step names, status labels (`UiStatus`:
  "Kontrolden geçti", "Mesajlar yazılıyor"), counters and fragments such as a time
  ("12 sn · en fazla 3 dakika") do not.
- **One name for one thing.** The steps are Brief, Kitle, Mesajlar, Onay, Gönderim,
  and every button, heading and sentence uses those names ("Mesajlara geç",
  "Mesajları üret"). One verb for one action ("Düzenle"). The same event reads the same
  everywhere: a timeout is "Yanıt süresi içinde gelmedi." in every step.
- **Spelling follows TDK.** Interface text (labels, statuses, errors, hints) is written
  as TDK writes it, circumflex included: "Yapay zekâ ile hazırlandı". The no-circumflex
  rule (rule A, D-19, FR-CNT-17) binds only the messages the model writes, the SMS and
  the email; it never applies to the interface (the user's rule).
- **Numbers, ranges, durations.** tr-TR digits everywhere ("2.000"); ranges as "1 ile
  100 arası", never "1-100"; durations in words ("12 sn", "en fazla 3 dakika").
- **The status says this moment.** "Mesajlar yazılıyor" while text arrives,
  "Kontrolden geçti" once the backend has passed it. A status ahead of or behind
  reality misleads.
- **A destructive action names what it destroys before it happens**, next to its
  button: a warning banner when the screen is that action (the brief edit form:
  "Kaydederseniz kitle ve mesajlar silinir."), one muted line under the buttons when it
  is a secondary action beside the main one ("Yeniden üretirseniz kayıtlı mesajlar
  silinir; ..."). A step that is being redone keeps its finished steps finished until
  the save.
- **An action that is locked says why** in one line next to it, or is not shown while
  it cannot open on this screen.
- **An action that cannot be undone says what it does, with its numbers, right above
  its button**, at body size: "Onaylarsanız 246 kişiye SMS (en uzun isimle kişi başı 2,
  yaklaşık 492 SMS) ve 282 kişiye birer e-posta gönderilmek üzere sıraya alınır. Sonra
  brief, kitle ve mesajlar değiştirilemez." The SMS cost is seen before the approval,
  as an estimate that says what it was counted on: a number measured on one recipient
  is never shown as a bound for the audience (the slice-reviewer, 07b); the exact
  count comes at send. A muted line under the buttons is for a secondary action only
  (slice 4, the ux-reviewer's U4).
- **An action that moves to another step shows the new step from its top.** Its button
  may sit at the bottom of a long page, and what says that it worked is at the top
  ("Onaylandı", "henüz hiçbir şey gönderilmedi"): the page goes to the top and the
  step's title takes the focus, without a smooth scroll (`07b-marketing-copy`, the
  ux-reviewer's U1).
- **A question comes before its answers.** A warning that asks to confirm sits above
  the buttons that answer it ("Yine de yeniden üret", "Vazgeç").
- **A conflict names what changed.** When another tab changed something meanwhile, the
  screen says which part ("SMS bu sırada başka bir yerde değişti.") and shows its
  current form.
- **A number is printed once.** When a count changes (counted again at approval), the
  new count replaces the old one in its own place, the old one stays beside it ("Gördüğünüz:
  246 kişi."), and the time line says when it was counted again; no second table of the
  same counts.
- **A text that cannot be saved gets no cost.** Over a limit, the edit field says by how
  much to shorten and its save waits; a cost line ("2 SMS olarak gidecek") speaks only
  of a text that can go out.
- **A link says where it goes.** "Düzenle" changes the thing beside it; going back to a
  step is "Kitleye dön".

## Pages a customer opens
Not every screen is the marketer's: a link in a message opens a page for the customer
(the unsubscribe question and its answer, a link that no longer works). The API serves
them as plain HTML; `web/src/styles/recipient.css` gives them the app's tokens, type and
primary button, built under the stable name `/assets/recipient.css` (slice 4, the
ux-reviewer's U9).
- The sender comes first, so the customer knows whose list or link it is: its name
  (`SENDER_NAME`, the name that signs the emails) at the top, prominent; the question
  or the answer in the middle of the page; the sender's legal identity at the bottom,
  quiet (the user's decision, 2026-11-30).
- The page speaks the customer's words: "bu listeden e-posta", never "kampanya", which
  is the marketer's word. Its title is a heading, without a period unless it asks.
- One question, one primary button; the answer page says what happened to which
  address (masked: "u***@example.com").
- A page for a link that does not work says so without telling more, and gives the one
  thing the customer can do, at body size, so it is not the quietest line on the page.
  A label and its number ("MERSİS 0000…") stay on one line.

## Primary and secondary information
- The first screen at each width holds what the marketer reads, decides or does here,
  and the primary action. Primary first in every row of actions, then secondary.
- Process and trust details (attempts, elapsed time, what was checked, how a count was
  made, the time window) are kept, because they show the work was checked, but they
  are secondary: one muted line, or `UiDetails` ("Ayrıntılar"), closed by default.
  When a screen has more than one, each names what it holds ("SMS ayrıntıları"), and
  one that explains a status sits under that status.
- In a form, an error sits right under its field, above the hint.
- A message is shown as the customer gets it: the name rendered with the audience's
  longest name (every count on the screen refers to it, and the screen says so), the
  link and the legal footer included, and what the app adds (name, link, footer)
  visibly marked. A switch above the messages renders them for a recipient without a
  name too; the cost line keeps counting the worst case and says so.
- The raw template appears only in an edit field. "Düzenle" turns the message's box into
  its field in place, so the template and its preview are never on screen together; the
  cost of the SMS follows the typing right under the field, with the characters that
  cause it when they are the marketer's own (slice 4).

## Hierarchy, spacing and alignment
- **Two weights of column.** The work column carries the page: `h1` above, content at
  body size and larger. The reference column recedes through its labels: `UiSection
  quiet` (a small muted label, a link-style action), the audience summary at
  `--font-size-sm`. The brief stays at body size: it is the source the marketer checks
  the copy's numbers against, so it must read as easily as the copy (the user's rule).
- **Steps are readable.** `UiSteps` names are at body size. The current step is the
  only accented one; finished steps are quiet with a check; later steps are muted and
  dashed. On a phone the bars stay and one line says "Adım 3/5, sonra Onay"; the title
  right below names the step, so the line does not repeat it.
- **Spacing by relation**, the same gap for the same relation everywhere:

  | Relation | Gap |
  |---|---|
  | Steps, title and the columns of a page | `--space-8` |
  | Between the two columns, side by side or stacked | `--space-12` |
  | Between the parts of a step when a part holds groups of its own (the approval step's channels, messages and approval sentence) | `--space-12` |
  | Between groups in a column (the SMS, the email, the actions; the brief and the audience in the reference column, stacked or not) | `--space-8` |
  | A heading and what it names (a section title and its content, "SMS" and its box) | `--space-3` |
  | A small label and what it names (a `quiet` section's label, a field's label) | `--space-2` |
  | Between the fields of a form | `--space-6` |
  | A form's fields, its outcome and its buttons (the buttons stay with what they save) | `--space-3` |
  | Within a group (a box and its notes, the switch and the legend, lines of a list) | `--space-2` |

  Outer gaps are larger than inner ones; a section head with an action is no taller
  than one without, so both columns start on one line. A block that may be empty is
  not rendered, so it never adds a gap of its own. The messages step was measured in
  `07b-marketing-copy` (the user found its gaps uneven): "SMS" and "E-posta" sat 8px
  above their boxes while every other heading sat 12px above its content, the
  reference column stacked at 24px while the work column used 32px, and the AI label
  sat in the switch's block; all three now follow this table.
- **Icons sit on the text's line.** An icon next to words (a status, a step, a banner)
  is centred on the line and the row aligns on the words' baseline, never on the
  icon's edge. `UiStatus` and `UiSteps` do this; a view never adjusts it with a margin.
- **What the marketer may need while something runs stays still.** "İptal" sits on the
  status line, not under content that grows; a box that fills while text streams has
  its height from the start, the added link and footer included.
- **One look, one meaning.** Muted text inside a message box means the app added it
  (the legal footer). A draft that will not be used says so in words beside its box
  ("Bu taslak kullanılmayacak."), and the legend that explains the marks is hidden
  while there is no usable copy.
- **A process has one shape in every state** (slice 5, the ux-reviewer's U3): a status
  word, a time, a sentence ("Sırada", "Gönderiliyor", "Tamamlandı", "Durum
  alınamıyor"). The time moves only when the process does ("onaydan bu yana 12 sn",
  "son gönderim 3 sn önce", the completion time), never a clock of when the page last
  asked, so a stall shows. When the state cannot be read, the screen says so in the info
  tone, keeps the last numbers with their age, and says whether the process goes on. When
  nothing has moved for a minute while work waits, the word says it in the warning tone
  ("Bekliyor"), with whether the waiting work is lost (U18). Waits are counted on the
  server's clock; "az önce" stands for the first seconds, never "0 sn" (U17, U20).
- **A live dashboard says what a wait is waiting for** (slice 7, D-26): the status word
  takes the first cause that holds: the worker stopped ("Durdu", with a warning
  banner), the campaign's messages go out ("Gönderiliyor"), other campaigns' messages
  go first ("Sırada", in the info tone, never a warning), nothing went out for a minute
  ("Bekliyor", with the cause the numbers show). A state of a second, such as a pause
  after a 429, never changes the word; it is said on its channel's quiet line. A
  technical signal is said in the marketer's words: the provider's rate limit ("hız
  sınırı"), never "429". A channel that gets nothing out while the other one sends
  says why in its part of the sentence (behind other campaigns, or refused by the
  provider), since the word stays "Gönderiliyor" (U1, R2).
- **Counts per channel sit side by side** on a dashboard, in one `UiCountTable`: a row
  per count, a column per channel, the base first ("Onaylanan"), the details and kinds
  of a count as `quiet` rows under it (indented, no hairline between them). Every row
  stays at zero, so a count of both channels is on one line and nothing jumps while the
  send runs; a row that can appear mid-run goes last (the kinds of "not sent"). Separate
  blocks per channel let their rows drift apart (slice 7, the ux-reviewer's U4).
- **On a dashboard each count has one carrier.** The table is the breakdown; the
  sentence above it says each channel's part in words while the send runs, and the
  result once it completed (the user's decisions). Nothing else prints a count again:
  no sub-line repeating its row, no second sentence with the same numbers (U5, U8).
- **A stopped process says what to do.** A banner for a service that stopped says the
  waiting work is not lost and the one thing the marketer can do ("teknik ekibe haber
  verin"), with how long it has been silent beside the status word ("44 sn'dir"),
  never "sinyal" (U3).
- **One name, one landmark.** A page has at most one region of a name: a block that
  repeats the name of a region below it ("SMS" in the counts and in the messages) is a
  heading, not a region.
- **A result leads; its exceptions follow, quieter** (slice 5, the ux-reviewer's U2 and
  the user's decision): the result at `.t-lead`, one line per channel with its base,
  what happened and what did not ("SMS: onaylanan 246 kişiden 240 kişiye 251 SMS
  gönderildi, 6 kişiye gönderilmedi."), so each count is printed once; then one sentence
  that says whether anything more happens to the exceptions ("bu kişilere yeniden
  gönderilmez"); then each kind in `UiFigure quiet` rows with its reason. Information,
  never red, and never heavier than the result. A result where most did not happen keeps
  its word in the warning tone (U11).
- **A count stays with its word** (slice 5, U12): a number and the word it counts
  ("246 kişiye", "251 SMS") never break across lines, and neither does "e-posta" at its
  hyphen.
- **A finished flow ends with its next action** (slice 5, the ux-reviewer's U10): under
  the result of a completed send, one link, "Yeni kampanya başlat", opens a new brief:
  an action's label, without a period (U16). The last step stays the current one while its page is open.

## Screenshot checklist
Score pass or fail, with the fix for every fail. Do not ship with a fail.
1. Hierarchy: is the sentence to approve the first thing read?
2. Flow: can you tell which step this is and what comes next?
3. Generic check: anything from the Don't list?
4. Spacing rhythm: outer > inner; no off-scale value?
5. Alignment: columns, labels and numbers on the grid; numbers right-aligned and tabular?
6. Type: one family; real scale contrast; body within the measure?
7. Colour: one accent, used little; statuses only as information?
8. Contrast and focus: text ≥ 4.5:1, controls and ring ≥ 3:1, ring visible on every control?
9. States: hover, focus, loading, empty, error and blocked all designed? Does a wait
   keep the final layout (a skeleton in the content's shape, a button saying what it
   does)?
10. Dark theme: graphite and re-balanced, no glowing surfaces?
11. Phone: at 390x844 the title, the step and the primary action are reachable without
    sideways scrolling of the page, and the step's work starts on the first screen?
12. Language: would the marketer understand every word, with no internal term and no
    text written for the model? Same name for the same thing? No model or assistant
    name, statuses without a subject, and one "Yapay zekâ ile hazırlandı" per section?
13. Truth: does every number mean what it looks like (cost, the name it was counted
    with), and does every status match the moment?
14. Punctuation: does every sentence end with a period, and no label or button?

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
