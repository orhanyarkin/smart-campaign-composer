# Delivery plan

Version 1, 2026-11-28, from the planning session (`ai-sessions/02-plan`). Requirements
are in `docs/SPEC.md` and decisions in `DECISIONS.md`. This file only says in which
order the work is done, what each slice closes, and when a slice counts as done.

## 1. Rules
- **Vertical slices.** Each slice ends with something that works end to end, from the
  UI or API down to the database and back. Slice 0 is the walking skeleton.
- **Order.** CASE's evaluation weights were removed from `docs/CASE.md`, so the order
  does not guess at points. It follows what CASE does say, then risk and dependency:
  - the AI requirements are "the most important part" of the case;
  - the core flow must be solid before anything else;
  - within that, the riskiest work goes first.
- **One closing slice per ID.** Every SPEC ID closes in exactly one slice ("Closes").
  Earlier slices may lay groundwork for it ("Starts"). A script check found no ID
  missing, duplicated or unknown.
- **README "Not done" is a burn-down list.**
  - Slice 0 lists every open ID with "planned: S<n>", and each slice removes its own.
  - So trace-check runs in CI from slice 0, and README is accurate at every commit.
  - Whatever is still listed at delivery is the honest "Not done" list (SPEC §2.3).
- **Closing slice = where the last proving test can run.** Some IDs are mostly built in
  one slice but close in a later one, because one of their tests needs later code. For
  example, FR-BRF-02's "edit after approval -> 409" needs the approval from S4.
- **One visual foundation.** Slice 1 sets up the design tokens for the light and dark
  themes, the shared components and the project ui-taste skill (FR-UI-01, FR-UI-02,
  TOOL-08). From then on:
  - every view uses them, and no slice invents its own style;
  - every UI change goes through the ui-taste skill;
  - accessibility (NFR-A11Y-01) is part of every UI slice, not a final pass.
- **Sessions.** One Claude Code session per slice, exported as `ai-sessions/NN-<name>`.
  This session is `02-plan`. A slice that spills over continues in `NNb-<name>`.
- **Bonuses** start only after the core gate (SPEC §10): every §6-§9 ID passes
  trace-check or is in README "Not done" with a reason, and CI is green on `main`.
- **Keep the documents in sync.** A changed decision is edited in `DECISIONS.md` in the
  same change, and SPEC "Code" paths are updated when the code lands.
- **Branches and pull requests** (D-18, TOOL-10). From slice 1 on, every piece of work,
  a slice or anything else, is done on its own branch and arrives as a pull request with
  a description. A slice opens its pull request as a draft at its start, so CI runs on
  every push, and marks it ready when the slice is done. The reviewer's findings are
  posted on it, and only the user merges. CLAUDE.md "Branches and pull requests" has the
  steps.

## 2. Definition of done (every slice)
1. `make verify` is green: lint, typecheck, `make test` with `-race`, trace-check, and
   the smoke run (compose up, API happy path, e2e, down).
2. CI is green on the slice's pull request, and again on `main` after the user merges
   it.
3. Every test named under the slice's IDs exists, carries `Covers:`, and passes.
   Validators have both `Accepts…` and `Rejects…` tests (NFR-TST-02).
4. README "Not done" no longer names the slice's IDs. README sections for the slice are
   updated, and outside-world claims carry a source and checked date, or "(assumption)".
5. From slice 1 on, the e2e happy path is extended to the slice's new end point.
6. The slice's demo works from a clean `docker compose up`.
7. The session is exported, `scripts/scrub-sessions --fix` then `--check` is clean, and
   Claude commits the export on the slice's branch, so the pull request carries it
   (D-18).
8. From slice 1 on: before the slice's draft pull request is marked ready, the
   `slice-reviewer` agent
   (TOOL-09) has reviewed the slice in a fresh context, from a file with the slice's
   diff. Each finding is fixed, or the reason it stays is written down, and all of them
   are posted with their outcome as one comment on the pull request.
9. When a slice or any other pull request changes a screen: once the screens are built,
   they are screenshotted in both widths and both themes (ui-taste skill), and the
   `ux-reviewer` agent (TOOL-11) reviews them with a manifest of the states, before the
   `slice-reviewer` runs. It judges the screens as the marketer sees them, not the code.
   Its findings are handled and posted like the slice-reviewer's (item 8).

## 3. Slices

| # | Slice | Session | Closes |
|---|---|---|---|
| — | Plan, decisions, SPEC v2 | `02-plan` | DEL-04 |
| S0 | Walking skeleton | `03-skeleton` | 21 IDs |
| — | Faster CI and the pull-request workflow, before S1 | `04-audience` | TOOL-10 |
| S1 | Audience and UI foundation | `04-audience` | 20 IDs |
| S2 | Streamed, validated content | `05-content` | 13 IDs |
| — | Screens written for the marketer, after S2 | `05c-marketer-ux` | TOOL-11 |
| S3 | Eval and model choice | `06-eval` | 3 IDs |
| S4 | Review, edit, approve | `07-approval` | 12 IDs |
| S5 | Send, with failures and recovery | `08-send` | 23 IDs |
| S6 | Failures and recovery: merged into S5 (the user's decision, 2026-12-01) | — | — |
| S7 | Live dashboard | `09-dashboard` | 5 IDs |
| S8 | Delivery check | `10-delivery` | 3 IDs |
| — | Developer tools, after S8 | `10b-dev-tools` | NFR-OPS-06, NFR-OPS-07 |
| B-1 | Scheduled send | `11-bonus-schedule` | B-1 |
| — | Copy without semicolons, developer docs, the same clone on every OS, after B-1 | `11b-copy-and-docs` | FR-UI-03, NFR-OPS-08 |
| B-2 | Content in the user's language | `12-bonus-language` | B-2 |
| B-3 | A/B variants | `13-bonus-ab` | B-3 |

### S0 Walking skeleton (`03-skeleton`)
- **Builds:**
  - Compose services: `db`, `migrate`, `seed` (job skeleton), `api`, `worker`,
    `mock-provider` (health only for now), and `web` (nginx proxying `/api` and `/r/`
    with buffering off). Plus the `test` profile and healthchecks. Defaults use
    `${VAR:-default}`, so no `.env` is needed.
  - Backend:
    - config (env, validation, no secret defaults), `clock`, and `obs` (slog JSON,
      `/healthz`, `/readyz`, `/metrics` with the HTTP series);
    - the API error envelope and panic recovery;
    - the pgx pool;
    - our own migration runner: checksum, one transaction per file, advisory lock,
      forward only (D-11).
  - Web: Vite + Vue + TypeScript with vue-router 4.
    - A plain status page reaches the API through nginx; slice 1 restyles it.
    - vitest, ESLint (`vue/no-v-html` at error), vue-tsc and Prettier.
    - A first Playwright test.
  - Makefile targets: `test` (everything in containers), `lint`, `typecheck`, `trace`,
    `smoke`, `verify`.
  - Scripts:
    - `scripts/trace-check`, with the README "Not done" burn-down;
    - `scripts/readme-commands`;
    - `scripts/scrub-sessions` with `scrub-allowlist.txt`;
    - shell tests.
  - CI jobs: `lint`, `test`, `security`, `trace` and `readme-smoke` (with e2e).
    - `security` runs gitleaks (including `ai-sessions/`), govulncheck and npm audit,
      and, added before S0 closed, Trivy on every runtime image (NFR-SEC-07, D-15).
    - Dependabot proposes weekly dependency updates as pull requests (NFR-SEC-08).
    - Every action is pinned by SHA, and permissions are `contents: read`.
    - There are no secrets, and `scrub-sessions --check` runs.
  - `.claude` hooks: `block-env-bash.sh` and `format.sh`, with their tests, wired into
    `settings.json`.
  - CLAUDE.md gets Commands, Layout, and "run `make verify` before saying a task is
    done".
  - README skeleton: setup, the "AI tooling" table, and the "Not done" burn-down.
  - `.env.example` lists every key known so far.
  - Slice 0 also scrubs the existing exports 00-02.
- **Closes:** DEL-02, DEL-05, DEL-06, DEL-07, NFR-CON-01, NFR-TST-01, NFR-TST-03,
  NFR-TST-04, NFR-OPS-02, NFR-OPS-03, NFR-SEC-02, NFR-SEC-04, FR-OBS-03, TOOL-01,
  TOOL-02, TOOL-03, TOOL-06, TOOL-07, TOOL-09 (added at the S0 checkpoint), NFR-SEC-07
  and NFR-SEC-08 (added before S0 closed).
- **Starts:** NFR-REL-04 (migration tests), FR-OBS-02 (HTTP series), TOOL-05 (the
  `verify` target), DEL-03, TOOL-04 and NFR-OPS-05 (the README tables). Reopened in
  `03b-skeleton`, because a part of each is not met yet:
  - NFR-OPS-01 and DEL-01: the stack comes up from a clean clone with the mock
    provider, but the seed is a job skeleton, so both close in S1 with the seed data;
  - NFR-REL-01: the API errors, the panic recovery and the DB statement timeout are
    in, but there is no provider call yet, so it closes in S5 with the provider
    adapter's timeout test.
- **Done when:**
  - On a clean clone, `docker compose up` brings every service healthy within 5
    minutes.
  - `http://localhost:8080` shows the status page, which reaches the database through
    nginx and the API.
  - All five CI jobs are green.
  - `scrub-sessions --check` is clean on exports 00-02.
  - The hook tests and the `TestMigrations_*` tests pass.
- **Retires:** setup, CI and hook problems that would otherwise block every later
  slice.
- **Checkpoint:** after S0, decide whether the independent reviewer agent (S-16) is
  needed. It is added only on a real need.
  - Decided after S0 (D-14): needed. The last checks of S0 were done by the agent that
    wrote the code, and they still found three real gaps. It is TOOL-09 and runs from
    slice 1 on.

### Before S1: faster CI and the pull-request workflow (`04-audience`, branch `ci-speed`)
- **Builds:** each README command runs once per CI run, `make status` without the
  toolbox, Go caches in the lint and test jobs while `readme-smoke` stays cold, and
  Trivy in its own `image-scan` job (D-17); the branch and pull-request workflow with
  its guardrails (D-18).
- **Closes:** TOOL-10. Changes NFR-OPS-02 (the `run-by-job` annotation), DEL-07 (the
  caches and the `image-scan` job), NFR-SEC-07 (the job that runs Trivy), NFR-OPS-01
  (`readme-smoke` stays cold) and TOOL-09 (the reviewer runs before the pull request).
- **Done when:** CI is green on the pull request, its description compares the job
  times before and after, and the user has merged it. It is the first pull request.

### S1 Audience and UI foundation (`04-audience`)
- **Builds:**
  - UI foundation, first:
    - `.claude/skills/ui-taste/` adapted to Vue (TOOL-08), with `tokens.css` (FR-UI-01);
    - colour tokens designed for light and dark from the start, following the system
      preference, with a header toggle (FR-UI-02);
    - the shared components in `web/src/components/ui/`;
    - the focus ring, the reduced-motion tokens, the contrast test for both themes and
      the token-literal check.
    - The S0 status page moves onto the tokens.
  - Brief: create (`Idempotency-Key`, 1-2000 runes), and edit back to `draft`.
  - Seed: 5,000 deterministic users, users A-D and the other edge cases, and re-anchoring
    on every start.
  - The status page and `/api/status` report the seeded user count next to the LLM
    provider, and the e2e test checks both on the stack `docker compose up` started
    (NFR-OPS-01, DEL-01).
  - LLM:
    - the provider interface and the mock (scripted and demo modes);
    - the Anthropic adapter on SDK v2: non-streaming, structured outputs, effort,
      `cache_control`, usage, and explicit retries and timeout;
    - the prompts, the generic repair loop, and the timeouts: per attempt, plus the
      180 s stage cap.
  - Segment:
    - strict decode, whitelist validation, and compilation to bound SQL;
    - the consent filter added by code;
    - the plain-Turkish description and the catalog endpoint;
    - the unsupported-criteria block;
    - preview counts per channel, with the window shown in `DISPLAY_TZ`.
  - UI:
    - the brief form;
    - `AudiencePanel`, with the elapsed time and "İptal" while Claude works, and a
      small note with the attempt count once the rule is validated;
    - requested channels are stored.
- **Closes:** FR-BRF-01, FR-AUD-01, FR-AUD-02, FR-AUD-03, FR-AUD-04, FR-AUD-06,
  FR-AUD-07, FR-AUD-08, FR-AUD-09, FR-AUD-11, FR-SEED-01, FR-LLM-03, FR-CNT-08,
  NFR-REL-04, FR-UI-01, FR-UI-02, TOOL-08, NFR-SEC-06, NFR-OPS-01, DEL-01.
- **Starts:**
  - FR-BRF-02 (edit back to `draft`), FR-AUD-10 (requested channels stored), and
    FR-LLM-01 and FR-LLM-02 (adapter and prompt for the audience call);
  - FR-AUD-05 (the campaign stays in `draft`, the response lists the criteria and the
    catalog, and `AudiencePanel` shows both). Its test also needs the 409s from content
    generation (S2) and approval (S4), so it closes in S4 (the user's decision, 2026-11-29);
  - NFR-SEC-01 (the audience attack rows) and NFR-REL-05 (LLM down);
  - NFR-CON-02 (parallel create);
  - NFR-A11Y-01 (contrast, reduced motion, keyboard on the brief and audience);
  - NFR-OPS-04 (the e2e test).
- **Done when:**
  - The sample brief shows the rule in plain Turkish, the window in Europe/Istanbul,
    and the count per channel.
  - After a clean `docker compose up`, the status page shows the seeded users and the
    mock LLM.
  - A brief with an unsupported criterion is blocked, and the screen shows the catalog.
  - The A-D tests pass, and a hostile value is bound, never executed.
  - "İptal" stops a running audience call, and the campaign stays in `draft`.
  - A scripted mock that fails once shows the note "2. denemede doğrulandı".
  - The e2e test reaches the counts.
  - Every colour and duration comes from the tokens, and the contrast test passes in
    both themes.
  - The theme follows the system until the marketer picks one, and the toggle remembers
    the choice.
- **Retires:** the SQL and consent boundary (the main security surface), and the
  shared UI base before more screens exist.

### S2 Streamed, validated content (`05-content`)
- **Builds:**
  - The content schema, the template variables and the no-suffix rule.
  - The link and number checks.
  - The worst-case render limits, with footer and link lengths.
  - Name normalisation, and SMS segment info from the shared vector file, counted with
    the Turkish single shift table (S-09, the user's choice of 2026-11-29).
  - Rule A for generated copy (FR-CNT-17, D-19, the user's choice of 2026-11-29): no
    character outside the GSM-7 tables in the SMS, no circumflex in the email except
    the brief's own words; the prompt states it, and the SMS footer and the fallback
    name are checked at startup.
  - The streaming adapter, and the incremental JSON parser feeding the SSE events. The
    parser is our own and the riskiest part, so it also gets a Go fuzz target against
    `encoding/json` (the user's request), and trace-check learns to count `Fuzz…`
    targets.
  - Repair on the stream: `invalid`, then the next attempt.
  - Honest failure screens for every way a generation can end without content
    (FR-CNT-09): the partial text is cleared, and the panel says what happened and what
    to do next.
  - A client disconnect cancels the call, and a newer generation supersedes the running
    one.
  - The SMS budget goes into the prompt, and generation stops early with
    `sms_budget_too_small`.
  - UI:
    - `ContentEditor`: live counters, a "Doğrulanıyor" badge, approval locked until
      validated, and `aria-live` state announcements;
    - the attempt number and the elapsed time against the 3-minute stage limit, with
      "İptal";
    - `ContentPreview` as plain text.
    - Two columns from the audience step on, the brief on the left (the user's choice,
      D-11), and a test that the shipped font files carry every Turkish letter.
- **Closes:** FR-CNT-01, FR-CNT-02, FR-CNT-04, FR-CNT-05, FR-CNT-07, FR-CNT-09, FR-CNT-10,
  FR-CNT-12, FR-CNT-13, FR-CNT-14, FR-CNT-17, FR-LLM-01, FR-LLM-02, NFR-SEC-01.
- **Starts:**
  - FR-CNT-03 (limits; the re-check on the frozen snapshot comes in S4);
  - FR-CNT-06 (links; the manual-edit path comes in S4);
  - FR-CNT-15 and FR-CNT-16 (their link lengths are counted);
  - FR-AUD-05 (content generation for a blocked campaign -> 409);
  - NFR-CON-02 (parallel generate), NFR-A11Y-01 (the `ContentEditor` live region).
- **Done when:**
  - "Mesajları üret" fills the fields live, with counters.
  - The scripted mock shows invalid -> "Yeniden deneniyor 2/3" -> validated, with the
    attempt number and the elapsed time on screen.
  - "İptal" and a disconnect both cancel the LLM call. After a cancel, the campaign is
    `audience_ready` with no content.
  - The stage cap ends a slow generation at 3 minutes with `llm_timeout`.
  - Every NFR-SEC-01 attack row is rejected.
  - The shared vector file passes in both Go and vitest.
- **Retires:** the most complex AI part: the incremental parser and the validators.

### After S2: screens written for the marketer (`05c-marketer-ux`, branch `marketer-ux`)
- **Why:** the user and a non-technical tester found the S1 and S2 screens correct but
  written like a debug screen: encoding names, attempt counters, repair notes meant for
  the model, a "152 / 160" counter on an SMS that goes out as two parts, unfinished
  sentences, and sections of equal weight.
- **Builds:** the writing, hierarchy and alignment rules in the ui-taste skill; the
  brief, audience and content screens rewritten to them; a code on every content
  problem, so the screen says it in the marketer's words while the model keeps its
  repair note (D-21); and the `ux-reviewer` agent (D-20), whose first run on the old screens
  found most of the user's points without seeing them.
- **Closes:** TOOL-11. Changes FR-AUD-05, FR-AUD-11, FR-CNT-09, FR-CNT-10, FR-CNT-13
  and FR-UI-01 (what the screen shows, not what is checked), and D-11 (the phone
  layout).
- **Done when:** the after screens, in both widths and themes, are next to the before
  screens in an artifact, the `ux-reviewer` has reviewed the after screens, and the
  user has merged the pull request.

### S3 Eval and model choice (`06-eval`)
- **Builds:**
  - `cmd/eval` and `internal/eval`: deterministic graders and the 26 cases.
  - `eval/prices.json` (JSON, so no YAML library is added, D-11), with a source and
    checked date on each entry, and the token sizes the estimate assumes.
  - The pre-run estimate (expected cost plus the worst-case bound) and the `YES=1`
    gate.
  - Models run cheapest first, and a cap stop saves partial results.
  - The report.
  - One SMS where the copy allows (the user's decision, 2026-11-30, in the `marketer-ux`
    pull request): the screen now says "2 SMS olarak gidecek", but the content prompt
    still budgets the SMS by the 160-character limit only, so Turkish letters often
    make the worst-case render two parts.
    - Changed at the start of S3 (`06-eval`, the user's decision): measure first, then
      decide. A `one-part` form of the content prompt gives the single-part budget
      (FR-CNT-03) beside the current form, and the sample run measures both with the
      single-SMS rate (EVAL-02). The user picks the form the app ships before phase 1.
    - Changed again after the samples (the user's decision, D-09): four briefs per
      model could not carry the choice, so phase 1 runs both forms on all 26 and the
      user picks the form from that.
  - The circumflex rate per field and a closed list of Turkish spelling checks, such as
    a capital letter after the comma that follows the name (EVAL-02, the user's
    request). They are measured only; the validator does not change.
  - Every run writes its raw record, its report and a ledger row with its cost, so
    every dollar is accounted for and a run can be graded again for free.
  - The readme-commands `needs_real_key` minor (S0 review), with the README eval block
    as its fixture.
- **The user runs** (this spends the user's money and needs the key, so Claude does
  not run it; Claude prepares each command and its estimate):
  - the key of the project's own workspace goes into `.env`;
  - the sample run, then the decisions it settles (the A-41 gates and latency
    thresholds, phase 1's cap, and running both prompt forms in phase 1);
  - phase 1 with both prompt forms, from which the user picks the form;
  - then phase 2 for each call's winner, that call only.
  - The budget is $110 of credit with a $20 monthly limit; the caps per run add up to
    $14.20 (A-42). Real time, not batches (D-22).
- **Closes:** EVAL-01, EVAL-02, EVAL-03.
- **Done when:**
  - `eval/results/` holds every run's record, report and ledger row, committed.
  - D-09 is updated: the table, the numbers, a link to the phase 1 and phase 2
    reports, and the status set to accepted.
  - `.env.example` and the config defaults match, and
    `TestConfig_DefaultModelsMatchDecisionsRecord` passes.
  - If no model passes the gates:
    - prompt fixes go in with their tests;
    - a re-run happens only within the remaining budget;
    - otherwise the trade-off is recorded, as A-41 says.
- **Retires:** the first contact with the real API (does it accept our schemas?), prompt
  quality against the gates, and a one-shot budget. This is done right after content,
  while the prompts and validators are fresh.

### S4 Review, edit, approve (`07-approval`)
- **Builds:**
  - `PUT content` with `base_content_hash`, through the same validator.
  - The preview with the longest name and the fallback name.
  - The approve endpoint:
    - it takes the content hash and changes state conditionally;
    - snapshot and deliveries are written in one transaction;
    - `audience_changed` when a count grew, 422 for an empty frozen audience;
    - the approval record;
    - limits are validated again on the frozen snapshot.
  - The short-link code and the `/r/` redirect, to the stored target only.
  - Unsubscribe tokens and the unsubscribe endpoint.
  - `ApprovalPanel` and `ApprovalSummary`: a 409 shows the current content, and both
    counts are shown.
  - The user's decisions at the start of `07-approval` (2026-11-30):
    - 1A: a switch above the messages renders them for the longest name or for a
      recipient without a name; the SMS cost line always counts the worst case.
    - 2A: "Düzenle" turns a message box into its edit field in place; the SMS cost, its
      cause and the characters behind it follow the typing below the field, and cost
      never blocks a save.
    - 3A: when the frozen snapshot's longest name makes the copy too long, nothing is
      approved, and the screen opens the edit; only the selected channels are checked.
    - 4A: the freeze is a third named SQL exception, `FreezeAudience` (D-13).
    - 5A, narrowed by the user: the emoji joiner only inside an emoji sequence, so it
      cannot dodge the link or the name checks; no zero-width non-joiner.
    - The unsubscribe link asks first (a GET page, a POST unsubscribes) and every email
      carries the RFC 8058 one-click headers, which Gmail and Yahoo ask of bulk
      senders (D-08). The headers go into the payload in S5.
    - What was approved cannot change: the approval row keeps the copy and the rule,
      a database trigger guards the campaign row, and the screens show the frozen
      counts (D-06).
    - Waits show a skeleton in the final layout's shape, with a quiet pulse and no
      shimmer, and buttons say what they are doing (a ui-taste rule).
- **Closes:** FR-BRF-02, FR-AUD-05 (approval for a blocked campaign -> 409, the last
  part of its test), FR-AUD-10, FR-CNT-03, FR-CNT-06, FR-CNT-11, FR-CNT-16, FR-APR-01,
  FR-APR-03, FR-APR-05, NFR-SEC-05, NFR-TST-02.
- **Starts:** FR-APR-02 (freeze and atomicity), FR-APR-04 (the routes test), FR-CNT-15
  (tokens and the endpoint), NFR-CON-02 (parallel edit and approve).
- **Done when:**
  - 20 parallel approvals write one snapshot and all return the same approval.
  - A stale hash gets a 409, and the UI shows the current content.
  - `/r/{code}?url=https://evil.com` goes only to the stored link.
  - The unsubscribe page asks, and its POST revokes consent idempotently.
  - The e2e test reaches "approved".
- **Retires:** concurrency at the irreversible step.

### Before S5: copy that reads like marketing (`07b-marketing-copy`, branch `marketing-copy`)
- **Why:** the user read the demo's and the eval's copy and found it weak as marketing:
  the benefit came last, no clear call to action, long suffixed words, "kampanya" (our
  word, not the customer's), a sign-off with no sender, and "Değerli müşterimiz" before
  copy written as "sen". The S4 screens also repeated a three-line legend on three
  screens, hid the AI label next to the name switch, and showed no SMS total before
  approval.
- **Builds:**
  - D-23: no stand-in name; without a name the form of address goes, and the worst
    case counts both renders. `FALLBACK_FIRST_NAME` is removed.
  - A sender name (`SENDER_NAME`) the system signs the email with, and the unsubscribe
    pages open with.
  - General copy principles in the content prompt (benefit first, one action verb
    before the link, short everyday words, the customer's words), from the user's
    points, real marketing SMS the user collected and published SMS guidance; the
    demo copy rewritten to them, with only the brief's facts.
  - EVAL-02 measures an action verb before the link in the SMS; the user reruns the
    content call for Opus 5.5 medium only.
  - Screens: one legend line, the AI label beside the messages' heading, the SMS total
    in the approval sentence, the unsubscribe pages, the spacing of the messages step.
- **Changes:** FR-CNT-03, FR-CNT-05, FR-CNT-10, FR-CNT-13, FR-CNT-14, FR-CNT-15,
  FR-CNT-17, EVAL-02; D-04, D-08, D-19.
- **Done when:** `make verify` is green, the user has run the content eval, the
  `ux-reviewer` (with the spacing rhythm as its explicit focus) and the
  `slice-reviewer` findings are posted on the pull request, and the user merges it.

### S5 Send, with failures and recovery (`08-send`, branch `s5-send`)
- **The user's decisions at the start of `08-send`** (2026-12-01):
  - S6 is merged into S5. Its failure cases (provider errors, 429, timeouts, retry
    and backoff, crashes, outages) are the same send path, so they are built with it
    rather than reopened in a later slice. S5 closes the IDs of both. FR-SND-07's "the
    pause shows on the dashboard" moves to FR-OBS-01 (S7), where the dashboard is.
  - The worker claims from the queue in batches and sends one message per provider
    request, asynchronously, with a bounded number of calls in flight per channel
    (D-24, which weighs batch requests against one request per message).
  - The SMS carries a sender ID of its own, `SMS_SENDER_ID` (D-25): `SENDER_NAME` is
    12 characters with Turkish letters, and a sender ID is at most 11 ASCII
    characters. `SENDER_NAME` stays the email's display name and signature.
  - The mock's random 429 drops from 5% to 1%, with `Retry-After: 1` (A-21). A 429
    pauses the whole channel (D-05), and at 5% one came every 0.2 s at full rate, so
    each channel stood paused most of the time (about 9 messages a second).
  - While a campaign sends, the campaign view asks for its state every 2 s and shows
    one line of progress; at the end it shows the outcome per channel and the SMS that
    went out. S7 replaces the polling with the event stream.
- **The user's decisions during `08-send`** (2026-12-01, on the reviewers' findings):
  - The result is one line per channel with the approved people, how many got the
    message (with the SMS that went out) and how many did not; the approval record below
    keeps its time and a recount note only (the ux-reviewer's U2).
  - A send that waits a minute with nothing going out shows "Bekliyor" (U18); there is
    no warning on screen that a new campaign reaches the same people again (no frequency
    cap, S-04; SPEC §2.2 and README say so).
  - When the last attempt leaves the outcome unknown, one confirming call with the same
    key follows; if that too gets no answer the delivery ends in a state of its own,
    `unknown`, never `failed` (D-05, the slice-reviewer's findings 1 and 4).
- **Builds:**
  - The worker process: one dispatcher per channel, graceful shutdown, and no claims
    while the database is down.
  - The queue behind the `Queue` interface: claims in batches with SKIP LOCKED, about
    one second of work per channel and none for a paused channel; lease, reclaim,
    release without an attempt, `next_attempt_at`.
  - The per-channel rate limiter, and a bounded number of provider calls in flight
    per channel.
  - Per attempt:
    - consent is read again right before the provider call;
    - at the first attempt the message is rendered for its recipient and checked, and
      the payload is stored with its SMS parts;
    - the idempotency key and the stored payload go through the provider adapter;
    - the provider call has the A-19 timeout, proven against a server that never
      answers (`TestProvider_CallToStalledServerTimesOut`, NFR-REL-01).
  - Retry: classification, backoff and both caps, and the confirming call after an
    unknown outcome. A 429 pauses the whole channel.
  - Recovery from accept-then-drop, and from a crash through lease expiry.
  - Mock provider:
    - the send API with the idempotency key;
    - its own per-channel token bucket, answering 429 above it;
    - dedupe by key, with 422 for a different payload;
    - the delivery count endpoint;
    - the seeded failure profile, and scripted responses behind a flag.
  - The campaign moves from `sending` to `completed`, and the campaign view shows the
    progress and the final counts.
  - The exact SMS count (the user's decision, 2026-12-01, `07b-marketing-copy`): each
    SMS is counted in parts on the text that is sent, when it is rendered for its
    recipient, and the count is stored on its delivery. The SMS that went out are the
    parts of the accepted ones; the campaign view shows them, and the dashboard (S7)
    too. Before the send the screens give an estimate on the longest name only
    ("yaklaşık 492 SMS", FR-CNT-10), since a shorter name with Turkish letters can take
    one more part.
  - The chaos test, and the log PII test across api, worker and mock provider.
- **Closes:** FR-SND-01, FR-SND-02, FR-SND-03, FR-SND-04, FR-SND-05, FR-SND-06,
  FR-SND-07, FR-SND-08, FR-SND-09, FR-MCK-01, FR-MCK-02, FR-MCK-03, FR-MCK-04,
  FR-MCK-05, FR-APR-02, FR-APR-04, FR-CNT-15, NFR-CON-02, NFR-REL-01, NFR-REL-02,
  NFR-REL-03, NFR-REL-05, NFR-SEC-03.
- **Done when:**
  - With failures off, 1,000 messages per channel give zero rate-limit 429s and at
    least 90/s per channel, with at most 100 in any sliding second.
  - The chaos test passes: 20% 5xx, 10% 429, 5% drop and 2% 400, with a worker restart.
    Every delivery ends terminal, each key is delivered at most once, and the counts
    add up.
  - Killing the worker in compose during a send still ends with no duplicates.
  - An unsubscribe during the send skips the user's remaining email deliveries.
  - No seed name, email or phone appears in any log.
  - The e2e test reaches "completed" with the default failure profile on, and the
    terminal counts add up to the frozen total.
- **Retires:** the rate limit, claim concurrency, and duplicate sends under failure, the
  highest technical risk on the send path.

### S6 Failures and recovery: merged into S5
- The user's decision at the start of `08-send` (2026-12-01): the failure cases are
  built with the send path, and S5 closes this slice's IDs. There is no session
  `09-failures`; the later sessions moved up by one.

### S7 Live dashboard (`09-dashboard`, branch `s7-dashboard`)
- **The user's decisions at the start of `09-dashboard`** (2026-12-01):
  - 1A: the "Gönderim" step is the dashboard, with no page of its own, and its title
    says so ("Gönderim panosu"), since CASE says the dashboard shows the send (D-26).
  - 2A: per channel four tiles: sent (with the SMS that went out), waiting (with the
    retries), not sent (each kind apart below it) and outcome unknown. The throughput
    and the 429s go on a quieter line below; the slice 5 outcome line per channel stays
    on top once the send completes.
  - 3A: the dashboard's screenshot comes from a completed state recorded from a real
    run, and the README caption says so (A-33).
  - 4A: the slice closes all five IDs; CASE asks for the metrics and the health
    endpoints too.
  - 5: the status page shows the worker's heartbeat (the S5 ux-reviewer's U23).
  - With the plan: a stalled send is told from one queued behind other campaigns by
    the heartbeat and the count of messages ahead in the queue (D-26).
- **Builds:**
  - The SSE events endpoint: a snapshot on connect, then updates within 1 s. It
    replaces the campaign view's polling (S5).
  - Per-channel stats, including retrying, throughput, the 429 count, the pause state
    (FR-SND-07's dashboard part, moved here in `08-send`), the messages ahead from
    other campaigns, and the SMS that went out.
  - The worker heartbeat (migration 0009), a banner when it is stale, and a line on the
    status page.
  - The full metrics series, with the label test.
  - The "Gönderim" step as the dashboard, built from the shared tiles, with a
    throttled live region.
  - The full e2e test, plus a keyboard-only run to the completed dashboard, and the API
    happy path in the smoke run.
  - Screenshot baselines in the light theme only (A-33), and `make screenshots`.
- **Closes:** FR-OBS-01, FR-OBS-02, NFR-OPS-04, TOOL-05, NFR-A11Y-01.
- **Done when:**
  - The dashboard updates live, and a reconnect gets a full snapshot.
  - The stale-heartbeat banner shows.
  - `/metrics` exposes every required series.
  - The e2e test passes from brief to completed dashboard, and again with the keyboard
    only.
  - Screenshots are deterministic, and CI fails when they are stale.
  - The `make verify` smoke run covers the full API happy path.
- **Retires:** a CASE flow step with lower technical risk, so it comes after the risky
  send work.

### S8 Delivery check (`10-delivery`, branch `s8-delivery`)
- **The user's decisions at the start of `10-delivery`** (2026-12-01):
  - First fix three findings of the code tour (`09b-code-tour`): B1, a request the
    Claude API rejects gets its own code and the screen says, in the user's words, that
    it is a setting to fix; B4, a Postgres advisory lock lets one worker send at a
    time, with tests; B7, the eval report says when the case set changed since the run.
  - The README also gets a table of what the tests cover beyond the happy path, the
    slice 5 measurement, a short runbook, and "Looking back", from the tour's findings
    and from where the agent was wrong, taken only from `ai-sessions/` and
    `DECISIONS.md`, nothing invented.
  - `ai-sessions/README.md` gets the user's note, in Turkish as written with an
    English translation, and says that slice 6 merged into slice 5.
  - `typescript-lsp` and `jdtls-lsp` are turned off for this project; `frontend-design`
    is removed.
  - A clean clone runs `docker compose up`, `make test` and `make e2e` with no API key,
    and every README command is run, except the eval lines with `YES=1`, which spend the
    user's money; then the reviewers.
  - After the reviews: the README shows what the app is, how to set it up and how it
    is verified; the long forms move, unchanged, to documents under `docs/` that it
    links, with a short summary of each left behind. The `sh` blocks and the headings
    SPEC names stay; nothing is deleted. Then, at the user's look: the full table beyond
    the happy path and the runbook come back, the five or six most striking places where
    the agent was wrong stand in the README in short, and the messages step's image
    sits under the opening paragraph.
- **Builds:**
  - The full README:
    - setup from a clean clone and a short architecture summary;
    - "Known limitations" and the final "Not done";
    - scale notes on RabbitMQ/Kafka and a distributed limiter, each claim with a source
      or "(assumption)";
    - notes on auth/SSO/four-eyes, the link shortener, İYS and provider idempotency;
    - the final "AI tooling" table, the eval instructions, the screenshots and
      "Sources".
  - The plugin audit: unused plugins are removed.
  - The `.claude` audit.
  - SPEC "Code" paths are updated, and a dry run is made from a fresh clone.
- **Closes:** DEL-03, TOOL-04, NFR-OPS-05.
- **Done when:** the core gate (SPEC §10) is met, and the README steps pass
  `readme-smoke` from a clean clone.

### After S8: developer tools (`10b-dev-tools`, branch `dev-tools`)
- **Why:** the user asked for an API document that cannot drift from the code, with a
  page to try the API in, and for database access from a client such as DBeaver: both
  optional, on localhost only, with any new image pinned and scanned (2026-12-02). Not
  a bonus of the CASE, and no slice: work of its own, with its own pull request.
- **Builds:**
  - `backend/api/openapi.yaml` (OpenAPI 3.1) and `internal/openapitest`: the route
    test, the check of every test answer, the walk over every operation (D-27).
  - The `devtools` profile: `api-docs` (Swagger UI, 127.0.0.1:8088) and `db-proxy`
    (Postgres, 127.0.0.1:5433), one image built on the web image's nginx, scanned by
    Trivy and updated by Dependabot; `make devtools-check` in `make smoke` (D-28).
  - README "Developer tools", D-27 and D-28, and the D-11, D-12, D-15 and A-31 changes.
- **Closes:** NFR-OPS-06, NFR-OPS-07.
- **Done when:** `make verify` and `make security` are green, the `slice-reviewer`'s
  findings are posted on the pull request (no screen of the app changes, so no
  `ux-reviewer`), the user has connected DBeaver to the database, and the user merges
  it.

### B-1 Scheduled send (`11-bonus-schedule`, branch `b1-schedule`)
- **The user's decisions at the start of `11-bonus-schedule`** (2026-12-02, D-29):
  - The approval step offers "Hemen", the default, with the flow unchanged, or a date
    and time in Europe/Istanbul.
  - The audience still freezes at approval, and consent is checked again at send.
  - The worker takes nothing before the time. The past is refused; the time is at
    least 5 minutes and at most 7 days ahead, the 7 days because the frozen audience
    goes stale.
  - A scheduled send can be cancelled until the worker takes its first message, not
    only until its time.
  - A send whose time passed while the worker was not running is shown as late, with
    the cause, and can be cancelled. Nothing expires by itself: the marketer cancels a
    late send.
  - Changing the time, and approving a cancelled campaign again, are out of scope
    (`docs/LIMITATIONS.md`).
  - The dashboard shows when a send that has not started will start.
  - The tests prove at least: nothing before the time, the send starts at the time, a
    cancelled send sends nothing, a worker restarted while it waits still sends on
    time, and a past time is refused.
  - Screenshot baselines are refreshed if the screens change; the `ux-reviewer`, then
    the `slice-reviewer`.
- **Builds:** migration 0010 (`approvals.send_at`, the `cancelled` states, the guard
  trigger), the time window and the zone in the approval, the claim's second guard,
  the cancel endpoint, the send time in the stats, the stream ending on a cancel, the
  queue depth of due rows only; "Ne zaman gönderilsin?" on the approval step; the
  scheduled, late and cancelled states of the dashboard; the OpenAPI document, the e2e
  test and the screenshots.
- **Closes:** B-1.
- **Done when:** the definition of done (§2) holds, and a scheduled send shown in the
  running stack starts at its time and a cancelled one sends nothing.

### After B-1: copy, developer docs and portability (`11b-copy-and-docs`, branch `copy-and-dev-guide`)
- **Why:** the user's requests after B-1 (2026-12-02). The rule of no semicolon inside a
  UI sentence, made in B-1, was still broken by the older screens and the api's
  messages. A developer or an agent new to the repo had no guide. A clone made with Git
  for Windows broke `make test` with CRLF scripts. Not a bonus and no slice: work of
  its own, with its own pull request.
- **Builds:**
  - The older copy without semicolons, in the wording the user approved string by
    string, and the check that keeps it so (FR-UI-03).
  - `make test-go PKG=… TEST=…` and the same for `test-web`, `test-shell` and `e2e`.
  - `docs/DEVELOPING.md`: editor setup, the package map, adding a segment field or an
    endpoint, running one test.
  - `.gitattributes`, `.editorconfig` and the portability tests (NFR-OPS-08).
  - The monitoring row in LIMITATIONS and SPEC §2.2, the components to split next in
    LOOKING-BACK, the advisor in `ai-sessions/README.md`, and README and docs checked
    against the code.
- **Closes:** FR-UI-03, NFR-OPS-08.
- **Done when:** `make verify` is green, the `ux-reviewer`'s and the
  `slice-reviewer`'s findings are posted on the pull request, the session export is
  committed, and the user merges it.

### After 11b: the README demo (`11c-demo-gif`, branch `demo-gif`)
- **Why:** the user asked for a short demo GIF at the top of the README, of the app's
  real screen on the real Claude API, made again by a make target that CI does not
  run (2026-12-02). The user also ran the stack on a MacBook with Apple Silicon and
  make 3.81, which NFR-OPS-08 had only read. Not a bonus and no slice: work of its own,
  with its own pull request.
- **Builds:**
  - `web/demo/`: the recording of the sample brief with Playwright and the GIF made
    from it; the `demo` image and compose profile; `make demo` and `make demo-gif`
    (D-30).
  - `docs/media/demo.gif` at the top of the README, the shell tests of NFR-OPS-09, and
    the README, SPEC, CLAUDE.md and DEVELOPING.md lines for it.
  - The macOS run in README "Setup" and NFR-OPS-08.
- **Closes:** NFR-OPS-09.
- **Done when:** `make verify` is green, the user has seen the GIF before it is
  committed, the GIF opens on the branch's README on GitHub, the `slice-reviewer`'s
  findings are posted on the pull request (no screen of the app changes, so no
  `ux-reviewer`), the session export is committed, and the user merges it.

### Bonuses (after the core gate only)
- B-1 scheduled send (`11-bonus-schedule`), B-2 content in the user's language
  (`12-bonus-language`), B-3 A/B variants (`13-bonus-ab`).
- Each is its own slice, with the same definition of done.
- A bonus that is not done stays in README "Not done".

## 4. Cut order (if time runs short)
A cut removes a requirement, or a named part of one, together with its tests.
- SPEC is updated, and README "Not done" names the ID and the reason.
- If a slice overruns, its item on this list moves out of the slice to the end of the
  core work. It is cut only if there is still no time.
- Nothing that is already done gets cut.

Cut first at the top:
1. B-3 A/B variants.
2. B-2 content in the user's language.
3. B-1 scheduled send.
4. FR-UI-02 dark theme and toggle. The tokens stay semantic and ready for two themes;
   only the dark values, the toggle and their tests go.
5. FR-SND-07 whole-channel pause on 429. Fallback: only the affected delivery waits for
   Retry-After, and the separate cap of 20 stays.
6. Part of FR-OBS-01: the 10 s throughput tile and the 429 count tile. The status tiles,
   SSE and the heartbeat banner stay.
7. Part of FR-CNT-10: the SMS encoding and segment info. The live counters stay.
8. FR-AUD-10 channel pre-selection. Both channels then come pre-selected.
9. FR-CNT-16 SMS short link. Fallback: `{{campaign_url}}` only in email, and the SMS copy
   budget becomes 90 runes.

**Never cut:**
- the tests of every remaining feature;
- the backend validators;
- both consent checks, idempotency and the approval gate;
- accessibility (NFR-A11Y-01);
- CI, `make verify`, trace-check and `scrub-sessions`;
- an honest README "Not done".

## 5. What the user does
- Export each session to `ai-sessions/NN-<name>`. Claude cannot export a session.
- In S3, put the API key in `.env` and run the eval commands Claude prepares: the
  sample, then phase 1, then phase 2.
- Decide each checkpoint: S-16 after S0, and any cut from §4.
- Merge every pull request. Claude commits on the work branch, pushes it and opens the
  pull request, but never merges and never pushes to `main` (D-18).
