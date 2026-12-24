# Smart Campaign Composer: Specification

Version 2, 2026-11-28. Requirements source: `docs/CASE.md`. Security rules:
`.claude/claude-security-guidance.md`. The decisions here come from the spec interview
(`ai-sessions/01-spec`). Version 2 comes from the planning session
(`ai-sessions/02-plan`) and adds:
- the stack (D-11);
- the UI foundation with light and dark themes (FR-UI-01, FR-UI-02);
- accessibility (NFR-A11Y-01) and the ui-taste skill (TOOL-08);
- bounds on LLM requests and time, with a visible elapsed time and cancel (FR-AUD-11,
  FR-CNT-09, FR-LLM-03).
 Decisions with their alternatives are in
`DECISIONS.md`; the delivery order is in `docs/PLAN.md`. If this spec and the code
disagree, fix one of them in the same change.

## 1. Traceability rules
- IDs: `FR-<AREA>-NN` functional, `NFR-<AREA>-NN` non-functional, `TOOL-NN` Claude Code
  setup, `DEL-NN` deliverables, `EVAL-NN` model evaluation, `B-N` bonuses.
- Each requirement lists **Accept** (acceptance criteria), **Tests** (the tests that
  prove it) or **Proof**, and **Code** (planned location). Paths are planned; update them
  when the code lands.
- A **Proof** is written `path#marker`. It holds only if the file exists and contains the
  marker text (a Make target, a CI job name, a lint rule, a README heading). A file that
  merely exists proves nothing.
- Test names state the requirement (CLAUDE.md). Each test carries a `Covers:` comment
  (`// Covers: FR-AUD-02` in Go and TS, `# Covers: TOOL-02` in shell) on the comment
  lines directly above its declaration. One test may cover several IDs.
- How **Tests** names a test: Go `TestX_Y` (or a fuzz target `FuzzX_Y`, whose seed
  corpus `go test` runs as tests) and shell `test_x_y` in backticks; a vitest or e2e test
  as its full name in backticks after the word `vitest` or `e2e`. A vitest or e2e test
  carries that full name in its `it()` or `test()` call, with no `describe` prefix.
- **External claims:**
  - Every statement about the outside world needs a source link and a checked date.
    This covers providers, regulation, operators, the Claude API, prices and scale
    thresholds, in this spec and in the README (§13 shows the format).
  - A statement without a source is written "(assumption)".
  - Design choices are not claims and need no source.
- `scripts/trace-check` runs in CI and in `make verify`. Unless the README "Not done"
  section names the ID, it fails when:
  - a test named under the ID's **Tests** is missing, or does not carry `Covers:` for
    that ID (every named test is required, not just one);
  - a Proof of the ID does not hold;
  - an ID that names no test and no Proof has no `Covers:` test;
  - a NFR-TST-02 validator ID lacks an `Accepts…` or a `Rejects…` test.
- It also fails, for every ID, when:
  - a test has no `Covers:` comment, or cites an ID that is not in this spec;
  - "Not done" names an ID that is not in this spec;
  - a vitest or e2e file uses `describe.skip`, which would hide the tests in its block.
- A vitest or e2e test declared with `.skip` or `.todo` does not count as a test.
- An ID that "Not done" still names but that already passes every check is reported,
  not failed. A Proof marker can hold before its slice closes, so the slice decides when
  the ID leaves the list.
- Test layers:
  - **unit:** no DB;
  - **integration:** real Postgres from the compose `test` profile, mock LLM, mock
    provider;
  - **e2e:** Playwright against the running stack;
  - **vitest:** frontend.

## 2. Scope
### 2.1 In scope (core)
1. Brief -> segment rule via Claude (structured JSON, validated in the backend) ->
   audience count per channel.
2. SMS and email copy via Claude, streamed to the UI, validated after render.
3. Human review, editing and approval, with the approved content hash recorded.
4. Queued send to a mock provider: rate limit, retry, idempotency, consent re-check.
5. Live dashboard plus metrics and health endpoints.
6. Seed data, mock LLM, mock provider, `docker compose up`, `make test`.
7. CI pipeline (a CASE bonus, made core).
8. README, DECISIONS.md, ai-sessions/, eval set.

### 2.2 Out of scope (intentional; `docs/LIMITATIONS.md`, linked from README "Known limitations", repeats this table)
| Item | Reason / what a real system would do |
|---|---|
| Login, roles, SSO, four-eyes approval | One local operator assumed. Real: SSO, and the approver is not the author |
| Real SMS/email providers | CASE requires a mock. The provider adapter interface is the seam |
| Delivery reports (`delivered` status) | Only provider acceptance is known -> `accepted` |
| İYS integration | The user-table consent fields stand in for İYS |
| DKIM signing, SPF and DMARC | The sending provider signs, and RFC 8058 needs its signature to cover the unsubscribe headers (FR-CNT-15). The mock signs nothing |
| Third-party SMS link shortener | Our own minimal `/r/{code}` redirect covers SMS (FR-CNT-16) |
| Several sending workers | The limiter is in-process, so an advisory lock lets one worker send at a time and a second one stands by (D-01). A holder whose host drops off the network keeps the lock until TCP notices (assumption: OS keepalive defaults). Real: a distributed limiter (S-13) |
| SMS sender ID registration | Turkish networks take only a registered alphanumeric sender ID (§13); the sending provider registers it. `SMS_SENDER_ID` is an obvious placeholder (D-25) |
| A mock provider that survives a restart | Its dedupe record and delivery counts live in memory, so a mock restarted during a send forgets them. A real provider keeps them |
| Rule editing by hand, event-order operator, OR across fields | The rule only comes from the brief. See Suggestions |
| HTML email | Plain text only; the provider payload marks the language `tr` (FR-SND-03), and the app's own pages carry `<html lang="tr">` |
| Pause/cancel of a campaign that is already sending | Suggestion S-07. A scheduled send can be cancelled until the worker takes its first message (B-1) |
| Changing a scheduled send's time, approving a cancelled campaign again | One approval per campaign, and it is final (D-06, D-29): a cancelled campaign stays cancelled, and sending it after all means a new campaign from the same brief (the user's decision, 2026-12-02) |
| A scheduled send that expires when it is late | Not built (the user's decision, 2026-12-02, D-29): a send whose time passed while the worker was not running goes out when the worker is back. The dashboard says it is late, and the marketer cancels it if late is too late |
| Re-queueing failed messages that used up their retries | Suggestion S-05 |
| Frequency capping | Suggestion S-04. A new campaign is a new send: people who got an earlier campaign get the new one too, and the screen does not warn (the user's decision, 2026-12-01) |
| Multi-tenancy, UI localisation | Single tenant, Turkish UI |
| Data retention and KVKK deletion flows | Not part of the case |
| Monitoring, alerting and tracing | Each process serves `/metrics` in the Prometheus format, ready to be scraped (FR-OBS-02), and health endpoints (FR-OBS-03), and logs JSON with a request id. No Prometheus server, Grafana, alert or tracing runs; the dashboard and the status page are the views (the user's note, 2026-12-02) |
| Bonuses B-2..B-4 | Start only after the core is done (§10); B-1 scheduled send is done. B-1..B-3 are three of the CASE's four bonuses (its fourth, the CI pipeline, is core: DEL-07); B-4 is the user's own idea |
| Turkish grammar and fluency of the copy | No rule checks them, and the eval measures only the rules: a case suffix the verb does not take passes every check. The marketer reads every message before approving it, and that is where it is caught (D-09, the user's decision 2026-12-01). An LLM judge for the eval is B-4 |

### 2.3 Unfinished work
If an ID in §6-§9 is not done at delivery, the README "Not done" section names it and
gives the reason. trace-check enforces this, as described in §1.

## 3. Glossary
- **Brief:** the marketer's free text. Untrusted.
- **Rule:** the validated segment rule (JSON, versioned).
- **Preview:** an audience count "as of now", before approval.
- **Snapshot:** the audience frozen at approval, one row per (campaign, user, channel).
- **Delivery:** one snapshot row. It is the send unit and the queue job.
- **Idempotency key:** `sha256(campaign_id|user_id|channel)`.
- **Accepted:** the provider accepted the message. This does not mean the handset got it.
- **Display zone:** the time zone used for display and input (`DISPLAY_TZ`).
- **Worst-case render:** a template rendered with the longest value each variable can take
  for this audience.

## 4. User flow
### 4.1 Steps (UI in Turkish)
1. **Brief:** the marketer writes 1-2000 runes. The campaign is `draft`.
2. **Audience:** "Kitleyi çıkar" makes Claude return a rule, which the backend validates.
   While Claude works, the elapsed time and the limit show in words ("12 sn · en fazla
   3 dakika"), and "İptal" stops the request. The screen then shows:
   - the rule as plain Turkish;
   - the count per channel (consent applied) and the "as of" time;
   - under "Ayrıntılar", closed by default: the window start and end in the display
     zone, and the attempt the rule needed ("Kural 2. denemede kontrolden
     geçti.").
   If there are unsupported criteria, the flow is blocked. The screen shows what was not
   understood and the criteria that can be used, with an example each. Otherwise the
   campaign is `audience_ready`.
3. **Messages** (the step is called "Mesajlar" on screen): "Mesajları üret" opens an SSE
   stream.
   - The SMS and the email fill live, as the recipient with the longest name gets them.
   - The status says the moment, with no subject ("Mesajlar yazılıyor"), and the
     attempt and the elapsed time beside it in words ("2. deneme · 1 dk 12 sn · en
     fazla 3 dakika"). Approval is not offered until the backend has checked the copy.
   - The screen names no model or assistant (the model is chosen in the
     configuration); the messages carry one plain label, "Yapay zekâ ile hazırlandı",
     beside their heading: the page title on this step, the section title on the
     approval and sending steps (the user's decision, 2026-11-30: next to the name
     switch it read as the switch's label).
   - A rejected answer stays, dimmed, while it is rewritten ("Mesajlar kurallara uymadı,
     yeniden yazılıyor"); it is not shown as an error. "İptal" stops the generation.
   - On success the status reads "Kontrolden geçti", the SMS says how many messages it
     goes out as for the longest name ("En uzun isimle 2 SMS olarak gidecek."), and the
     campaign is `content_ready`.
4. **Review:** a preview renders with the longest name and for a recipient without a
   name, who gets the messages without the form of address (D-23): a switch above the
   messages ("En uzun isimle", "Adı kayıtlı olmayana") renders both messages for the
   recipient picked, and the SMS cost line always counts the worst case of the two (the
   user's decision 1A, 2026-11-30). The marketer may edit: "Düzenle" turns a message
   box into its edit field in place, with the raw text, and the SMS cost and its cause
   follow the typing below the field (decision 2A). Every save is validated again by
   the backend (FR-CNT-11).
5. **Approve:** channels are pre-selected from the brief, with each channel's count made
   again when the step opens. The messages that will go out are shown read-only.
   Approval counts the audience again at that moment, writes the snapshot, enqueues it
   and sets `approved`. If the frozen audience is larger than the count the marketer saw
   for any channel, nothing is approved, and the screen shows both counts and asks
   again. If it is smaller, approval passes and both counts are shown (FR-APR-05). From
   then on the brief, the audience and the messages cannot change, and the screens show
   the frozen counts (FR-APR-01). The counts are printed in one place, the channel rows:
   a recount puts the new count there with the one the marketer saw beside it. Right
   above "Onayla" one sentence says, with the numbers, that the messages are queued for
   sending and nothing approved can change. "Ne zaman gönderilsin?" offers "Hemen", the
   default, and a date and time in Türkiye time, at least 5 minutes and at most 7 days
   ahead (B-1); with a time, the sentence names it and says the audience is frozen now
   and only those who revoke consent drop out. Once approved, "Onay" is done and the page
   is the "Gönderim" step: the send's state with the frozen counts per channel (step 6),
   the approval's time, and the approved messages with their real links.
6. **Send:** the worker moves the campaign to `sending`, then `completed`. Once the
   campaign is approved, the "Gönderim" step is the live dashboard, titled "Gönderim
   panosu" (step 7). An event stream keeps it current within a second. While it sends
   it shows the state with its cause and one line of progress. At the end it shows, per
   channel in one line, the approved people, how many got the message (with the SMS
   that went out, counted per message as sent) and how many did not (FR-SND-09; the
   user's decisions, 2026-12-01). The approval's time and the approved messages stay
   below. A scheduled send shows its start time and a cancel until the worker takes
   its first message; a late one says so and why (B-1).
7. **Dashboard:** the "Gönderim" step itself, not a page of its own (D-26; the user's
   decision, 2026-12-01: CASE says the dashboard shows the send's state, so the title
   says it is one). One table holds the counts, a column per channel: approved, sent
   (for SMS with the SMS that went out under it), still to send (with the retries),
   outcome unknown and not sent (each kind under it); below it, quieter, the throughput
   over the last 10 s, the 429 answers and a pause (FR-OBS-01). A banner shows when the
   worker stops signalling.

### 4.2 Campaign states
`draft -> audience_ready -> content_ready -> approved -> sending -> completed`
- Editing the brief (before approval) -> `draft`. The rule and content are discarded.
- Starting a generation -> `audience_ready`. Content is cleared until the new content
  validates.
- After `approved`, editing the brief or the content -> 409.
- A scheduled send (B-1, D-29) stays `approved` until the worker takes its first
  message. Until then it can be cancelled: `approved -> cancelled`, which is final.

### 4.3 Delivery states
`queued -> sending (leased) -> accepted | failed | failed_validation | skipped_no_consent | unknown`,
and `queued -> cancelled` when a scheduled send is cancelled before it starts (B-1).
A retryable error puts the delivery back to `queued` with `next_attempt_at`; the UI shows
it as "retrying". `unknown` ends a delivery whose outcome no answer settled, even after
the confirming call: it may have gone out, so it is never counted as `failed`
(FR-SND-06, the user's decision, 2026-12-01).

### 4.4 Worked example: "did not purchase"
Rule: `city in [İstanbul]` AND `cart_add at_least 1 within 30d` AND
`purchase none within 30d`. Times are days before `now`.

| User | Events | Literal reading (chosen) | Abandoned-cart reading (S-01) |
|---|---|---|---|
| A | cart 25, purchase 20, cart 5 | excluded (purchase in window) | included |
| B | cart 10, purchase 40 | included | included |
| C | cart 40 | excluded | excluded |
| D | cart 3, purchase 1 | excluded | excluded |

The seed contains users of each type; FR-AUD-07 tests them.

### 4.5 SMS budget (runes, computed 2026-11-28)
SMS limit 160. The placeholders count as their rendered values. The footer is preceded
by one newline.

| Part | Draft v1 | Now |
|---|---|---|
| Legal footer + newline | 66 + 1 | 39 + 1 (`RET:ORNEK->0000 MERSIS:0000000000000000`, A-39) |
| Link | 143 (full UTM URL with the UUID twice) | 32 (`http://localhost:8080/r/Ab3dE9xQ`, FR-CNT-16), or 0 when there is no link |
| Longest first_name (seed edge case) | 30 | 30 |
| **Left for the copy** | **-80 (impossible)** | **58 with link, 90 without** |

- With a production-length short domain (`https://ex.co/r/…`, 24) and a link: 66.
- For an audience without names and with a link: 88. A recipient without a name gets
  the copy without the form of address, so no stand-in name takes room (D-23).
- With no name and no link: 120.
- The real budget is computed per audience from the actual config and the actual
  longest name, and it is sent to the prompt (FR-CNT-03). The validator remains the
  authority.
- Config guard: footer + SMS link must leave at least 60 runes for the name and the
  copy, or startup fails (FR-CNT-14).
- Email has no such squeeze. The body limit is 2000. The full UTM link (89, A-13) and the
  email footer fit easily.

## 5. Architecture (planned)
- **Compose services:**
  - `db`: Postgres.
  - `migrate` and `seed`: one-shot jobs.
  - `api`: Go, REST plus SSE.
  - `worker`: Go sender; one sends at a time, under an advisory lock (D-01).
  - `mock-provider`: Go.
  - `web`: the Vue 3 + Vite build behind nginx, which proxies `/api` and `/r/` to the
    api, with buffering off so SSE works.
  - A `test` profile runs the test containers.
- **Layout:**
  - `backend/cmd/{api,worker,mockprovider,migrate,seed,eval}` (`migrate` is the one-shot
    migration job)
  - `backend/internal/{config,clock,store,campaign,segment,content,llm,approval,queue,sender,provider,mockprovider,obs,httpapi,seed}`
  - `web/src/{views,components,components/ui,composables,api,styles}` and `web/e2e`
  - `eval/{cases,results}`, `scripts/`, `.github/workflows/ci.yml`, `.claude/hooks/`,
    `.claude/skills/`
- **Stack:** see D-11 in `DECISIONS.md`.
- **Tables:** `users`, `user_events`, `cities`, `campaigns`, `generations` (with
  attempts), `approvals`, `deliveries` (also the queue), `worker_heartbeat`,
  `channel_state`, `seed_state` (the seed's anchor, FR-SEED-01).
- **API (planned):**
  - `POST /api/campaigns` and `PUT /api/campaigns/{id}/brief`
  - `POST /api/campaigns/{id}/audience` and `GET /api/campaigns/{id}/audience` (the
    stored rule, described and counted again without the LLM)
  - `POST /api/campaigns/{id}/content/generate` (SSE response),
    `GET /api/campaigns/{id}/content` (the stored copy and its render context, for a
    reloaded page) and `PUT /api/campaigns/{id}/content`
  - `POST /api/campaigns/{id}/approve`
  - `GET /api/campaigns/{id}`, `GET /api/campaigns/{id}/stats` (the send's state per
    channel, slice 5), `GET /api/campaigns/{id}/events` (the same state as an event
    stream for the dashboard, slice 7) and `GET /api/segment/catalog`
  - On every process: `/healthz`, `/readyz`, `/metrics`.
  - The audience call answers 200 with the preview, or with `blocked` and the catalog
    when the rule lists unsupported criteria. A run that ends without a rule answers
    the error envelope: 422 `generation_failed` or `llm_refused`, 503
    `llm_unavailable`, 502 `llm_rejected`, 504 `llm_timeout`, with
    `details.attempts`; a client that went away gets no answer. 409
    `campaign_approved` after approval, 409 `brief_changed` when the brief was edited
    during the run (slice 1).
  - The content call refuses before the LLM with the error envelope: 409
    `audience_required` (no rule yet), 409 `audience_blocked` (FR-AUD-05), 409
    `campaign_approved`, 422 `sms_budget_too_small` with the budget in `details`
    (FR-CNT-03). Otherwise it answers 200 with the event stream of FR-CNT-09, whose last
    event is `validated`, `failed{code,message,attempts,errors}` (the codes of the
    audience call, plus `brief_changed`, `campaign_approved` when the campaign was
    approved meanwhile, and `internal` for an unexpected error) or `superseded` (slice 2).

## 6. Functional requirements

### 6.1 Brief (FR-BRF)
**FR-BRF-01 Create a campaign from a brief.**
- Accept:
  - A brief that is empty or longer than 2000 runes after trim -> 422.
  - Repeated `POST /api/campaigns` calls with the same `Idempotency-Key`, including 10 in
    parallel, create one campaign and all return it.
- Tests: `TestCreateCampaign_RejectsEmptyOrOverlongBrief`,
  `TestCreateCampaign_ParallelSameIdempotencyKeyCreatesOneCampaign` (integration)
- Code: `internal/campaign`, `internal/httpapi`

**FR-BRF-02 Editing the brief resets the campaign.**
- Accept:
  - Before approval, an edit sets `draft` and discards the rule and the content.
  - After approval, an edit -> 409.
- Tests: `TestUpdateBrief_DiscardsRuleAndContent`, `TestUpdateBrief_RejectedAfterApproval`,
  `TestAudience_BriefEditedDuringRunIsNotOverwritten` (a run saves only over the brief
  revision it started from)
- Code: `internal/campaign`

### 6.2 Audience (FR-AUD)
**FR-AUD-01 The rule is structured JSON, decoded strictly.**
- Accept: decoding rejects, with no coercion, each of:
  - an unknown field;
  - a `version` other than 1;
  - an unknown enum value;
  - a string where a number is expected;
  - truncated or invalid JSON.
- The structured-output schema (A-05) gives each condition one of the whitelist's
  shapes, as an `anyOf`: each shape has exactly its operator's parameters, all
  required, in the order field, op, then the parameters, and the shapes come from the
  whitelist table (S3, the user's decision of 2026-11-30). The eval's Haiku sample
  showed why: under one shape with every parameter optional, Haiku 5.5 left out
  `count`, `min` and `max` and wrote cities into ages, and 15 of 26 briefs got no
  valid rule in three attempts. Structured outputs support `anyOf`, alone in its
  object (the structured outputs page, checked 2026-11-30). Decode and Validate do
  not change, and Validate still checks every bound.
- Tests: `TestRuleDecode_RejectsUnknownField`, `TestRuleDecode_RejectsUnsupportedVersion`,
  `TestRuleDecode_RejectsUnknownEnum`, `TestRuleDecode_RejectsStringForInteger`,
  `TestRuleDecode_RejectsTruncatedJSON`, `TestRuleDecode_AcceptsSampleBriefRule`,
  `TestRuleSchema_MatchesTheDecoder`,
  `TestRuleSchema_GivesEachOperatorOnlyItsOwnRequiredParameters`
- Code: `internal/segment/rule.go`, `internal/segment/schema.go`, `internal/jsonschema`

**FR-AUD-02 Whitelisted fields, operators and values.**
- Whitelist v1:

  | Field | Operators | Value |
  |---|---|---|
  | `city` | `eq`, `in` | canonical names from `cities`, at most 20 |
  | `age` | `gte`, `lte`, `between` | integers 18-100, low <= high |
  | events `cart_add`, `purchase`, `product_view` | `at_least` (count 1-100), `none` | `within_days` 1-365 |

  A rule has 1-10 conditions, or 0-10 when it lists unsupported criteria (it is then
  blocked anyway, FR-AUD-05). `city` and `age` appear at most once each; event fields may
  repeat. `requested_channels` lists each channel at most once, and
  `unsupported_criteria` holds at most 10 items of 1-200 runes. A parameter that the
  (field, operator) pair does not take must be absent (D-02).
- Accept: anything outside the whitelist -> field-level error, and no query runs.
- Tests: `TestSegmentRule_RejectsFieldOutsideWhitelist`,
  `TestSegmentRule_RejectsOperatorNotAllowedForField`,
  `TestSegmentRule_RejectsWithinDaysOutOfRange`, `TestSegmentRule_RejectsUnknownCity`,
  `TestSegmentRule_RejectsTooManyConditionsOrValues`,
  `TestSegmentRule_AcceptsEveryWhitelistedFieldOperatorPair`
- Code: `internal/segment/validate.go`

**FR-AUD-03 SQL only from the whitelist, with bound values.**
- Accept:
  - Compiled SQL contains only identifiers from the code map, and every value is a bound
    argument.
  - Two rules that differ only in their values compile to identical SQL text.
  - A hostile value is bound and never executed.
  - golangci-lint gosec G201/G202 are errors.
- Tests: `TestCompileRule_UsesOnlyWhitelistedIdentifiers`,
  `TestCompileRule_SQLTextIndependentOfValues`,
  `TestAudienceQuery_HostileValueIsBoundNotExecuted` (integration),
  `TestAudience_AgeConditionsCountWholeYears` (integration),
  `TestAudience_AgeOnLeapDayCountsWholeYears` (integration)
- Code: `internal/segment/compile.go`

**FR-AUD-04 Code adds the consent filter.**
- Accept:
  - The rule schema has no consent field, and a consent-like field is rejected.
  - Every audience query (preview and freeze) adds the channel's consent and
    contact-present filter. The LLM cannot remove or change it.
- Tests: `TestSegmentRule_RejectsConsentField`,
  `TestAudienceQuery_AlwaysAppliesChannelConsent`,
  `TestAudienceCount_ExcludesUsersWithoutChannelConsent` (integration)
- Note (slice 1): the preview query is built and tested here; the freeze query of
  slice 4 uses the same channel filters, and
  `TestFreezeQuery_RunsTheCountsConditionsWithEveryValueBound` proves it (FR-APR-02).
- Code: `internal/segment/compile.go`

**FR-AUD-05 Unsupported criteria block the flow.**
- Accept:
  - A non-empty `unsupported_criteria` keeps the campaign in `draft`.
  - The response lists the criteria and the supported-field catalog. The catalog's
    descriptions are written for the marketer: an example first ("Örnek: son 30 günde
    hiç alışveriş yapmayanlar."), then the bounds in a short sentence, ranges as "1 ile
    100 arası" (ui-taste).
  - Content generation and approval -> 409.
- Tests: `TestAudience_UnsupportedCriteriaBlocksContentAndApproval`,
  `TestAudienceAPI_ReturnsSupportedFieldCatalogWhenBlocked`, vitest
  `AudiencePanel shows unsupported criteria and supported fields`
- Note (slice 1): slice 1 builds the first two bullets and the panel, but the 409s
  need the content endpoint (slice 2) and the approve endpoint (slice 4). So this ID
  closes in slice 4, when the last part of
  `TestAudience_UnsupportedCriteriaBlocksContentAndApproval` can run (PLAN, the user's
  decision of 2026-11-29).
- Code: `internal/campaign`, `internal/segment/catalog.go`,
  `web/src/components/AudiencePanel.vue`

**FR-AUD-06 Rolling window on an injected clock.**
- Accept:
  - `within_days N` means `occurred_at` is in `[now - N*24h, now]`.
  - `now` comes from the injected clock; no code outside `internal/clock` reads wall time.
- Tests: `TestAudience_EventAtWindowStartIsIncluded`,
  `TestAudience_EventJustBeforeWindowIsExcluded`
- Code: `internal/segment`, `internal/clock`

**FR-AUD-07 Literal semantics of "did not purchase" (§4.4).**
- Accept: users A-D get the "literal" column result.
- Tests: `TestAudience_SampleBrief_ExcludesUserWithPurchaseInWindow` (A),
  `TestAudience_SampleBrief_IncludesUserWhosePurchaseIsBeforeWindow` (B),
  `TestAudience_SampleBrief_ExcludesCartAddBeforeWindow` (C) (integration)
- Code: `internal/segment`

**FR-AUD-08 Preview counts and window display.**
- Accept:
  - The preview returns a count per channel, the as-of time, and the window start/end
    formatted in `DISPLAY_TZ`.
  - Changing `DISPLAY_TZ` changes only the formatting, not the counts.
- Tests: `TestAudiencePreview_ReturnsPerChannelCountsAndWindowInDisplayZone`,
  `TestDisplayZone_ChangesFormattingNotCounts`,
  `TestAudienceAPI_ShowsTheStoredRuleAfterReload` (a reload recounts the stored rule)
- Code: `internal/campaign`, `internal/config`

**FR-AUD-09 Code writes the plain-Turkish rule description.**
- Accept:
  - The description is produced only from the validated rule, never from LLM text.
  - Every whitelisted field/operator pair has a description template.
- Tests: `TestDescribeRule_SampleBriefGolden`,
  `TestDescribeRule_CoversEveryWhitelistedFieldOperatorPair`
- Code: `internal/segment/describe.go`

**FR-AUD-10 Requested channels set the default selection.**
- Accept:
  - `requested_channels` from the audience output pre-selects channels on the approval
    screen. An empty list means both.
  - The marketer can change the selection.
- Tests: `TestAudience_RequestedChannelsStoredForDefaultSelection`, vitest
  `ApprovalPanel preselects requested channels`
- Code: `internal/campaign`, `web/src/components/ApprovalPanel.vue`

**FR-AUD-11 The audience request shows elapsed time, can be cancelled, and reports its
attempts.**
- Accept:
  - While the audience call runs, the panel shows the elapsed time and the stage limit
    (FR-LLM-03) in words, "1 dk 12 sn · en fazla 3 dakika", never as a clock (ui-taste).
  - "İptal" aborts the request. The backend cancels the LLM call, and the campaign
    keeps its state: a first run leaves it in `draft` with no rule, and a rerun keeps
    the rule it had.
  - The audience call does not stream, so the attempt number is not shown while it
    runs.
  - The response carries the number of attempts the rule needed (`attempts`, 1-3). The
    panel keeps it as secondary information, under "Ayrıntılar" (closed by default):
    "Kural 2. denemede kontrolden geçti."
- Tests: `TestAudience_CancelStopsLLMCallAndKeepsCampaignDraft`,
  `TestAudienceAPI_ReturnsAttemptsUsed`, vitest
  `AudiencePanel shows elapsed time and cancels the request`, vitest
  `AudiencePanel shows the attempt count under its details`
- Code: `internal/campaign`, `web/src/components/AudiencePanel.vue`,
  `web/src/composables/useElapsed.ts`, `web/src/components/ui/UiDetails.vue`

### 6.3 Content (FR-CNT)
**FR-CNT-01 Content is structured JSON, decoded strictly.**
- Accept:
  - The shape is `{sms:{body}, email:{subject, body}}`. Unknown fields are rejected, and
    every field must be non-empty after trim.
  - A duplicated key, a missing one and a key in another case are rejected too.
    `encoding/json` alone keeps the last of two keys and matches keys in any case, so the
    text the stream showed could differ from the text that was validated.
  - The subject is a single line. Control characters other than `\n` are rejected, and
    so are the invisible format characters (Unicode Cf) and the line and paragraph
    separators (U+2028, U+2029). Cf holds the bidirectional controls (U+061C, U+200E,
    U+200F, U+202A-U+202E, U+2066-U+2069), which can make text read differently from
    what it is, and the zero-width spaces, the word joiner and the soft hyphen, which
    could hide a suffix after `{{first_name}}`, a link or a number from the other
    checks. A no-break space is a space and stays allowed.
  - One exception, for emoji a marketer types (the user's decision 5A, 2026-11-30): the
    zero-width joiner U+200D is accepted only inside an emoji sequence, between two
    emoji (each optionally followed by its variation selector or skin tone), as in
    👨‍👩‍👧. The variation selectors U+FE0E and U+FE0F and the skin tones are accepted only
    right after an emoji, or in a keycap (`1️⃣`). Anywhere else each is a
    `control_character` problem, so none can sit inside a word, a link or a number.
    The zero-width non-joiner U+200C stays refused.
  - An emoji is a code point in Unicode's "Symbol, other" category, or one of the twelve
    with the Emoji property outside it (‼ ⁉ ℹ ↔ ◻ ◼ ◽ ◾ ⤴ ⤵ 〰 〽; Unicode emoji-data.txt
    18.0.0, https://www.unicode.org/Public/UCD/latest/ucd/emoji/emoji-data.txt, checked
    2026-11-30, compared with Go's category tables).
  - The same check runs on generated copy, so a generated email may carry an emoji
    sequence too; rule A still keeps emoji out of a generated SMS (FR-CNT-17).
  - The link check reads the text with every combining mark, joiner and selector taken
    out, so a mark inside "evil.com" cannot hide the domain (FR-CNT-06); the suffix
    check already refuses a mark right after `{{first_name}}` (FR-CNT-04).
- Tests: `TestContentDecode_RejectsUnknownField`, `TestContentValidate_RejectsEmptyField`,
  `TestContentDecode_RejectsDuplicateMissingOrRecasedKey`,
  `TestContentValidate_RejectsMultilineSubject`,
  `TestContentValidate_RejectsControlCharacters`,
  `TestContentValidate_AcceptsWellFormedContent`,
  `TestContentValidate_AcceptsJoinerAndSelectorsInsideEmojiSequences`,
  `TestContentValidate_RejectsJoinerOrSelectorOutsideEmojiSequences`,
  `TestContentValidate_RejectsMarksThatSplitALink`
- Code: `internal/content/schema.go`, `internal/content/links.go` (the link check reads
  past marks)

**FR-CNT-02 Variable whitelist and strict placeholder syntax.**
- Accept:
  - Only `{{first_name}}` and `{{campaign_url}}` are allowed, and `{{campaign_url}}` only
    in bodies.
  - Rejected: unknown variables, and malformed forms (`{first_name}`, `{{ first_name }}`,
    `{{first_name}`, `{{FIRST_NAME}}`).
- Tests: `TestTemplate_RejectsUnknownVariable`, `TestTemplate_RejectsMalformedPlaceholder`,
  `TestTemplate_RejectsCampaignURLInSubject`, `TestTemplate_AcceptsWhitelistedVariables`
- Code: `internal/content/template.go`

**FR-CNT-03 Limits are counted in runes after a worst-case render.**
- Accept:
  - Limits: SMS <= 160 runes and email body <= 2000 (A-11), both including the legal
    footer (FR-CNT-14); email subject <= 80.
  - The worst case is the larger of two renders: with the audience's longest normalised
    first_name, and without a name, as a recipient without one gets the copy (FR-CNT-05,
    D-23). Both use the real link length for the channel (FR-CNT-16) and the real
    unsubscribe-link length. The nameless render is never longer in runes, but its
    capital İ can move an SMS in the default alphabet to the Turkish table and cost a
    part more, so the lengths and the SMS parts take the larger of the two.
  - Before the call, the backend computes the SMS copy budget with and without a link
    (§4.5) and puts both numbers in the prompt.
  - If the budget without a link is below 30 runes, generation stops before calling the
    LLM with `sms_budget_too_small`, and no tokens are spent.
  - The content prompt has two forms (the user's decision, 2026-11-30). `current` gives
    the rune budgets above. `one-part` also gives the single-part budget and asks the
    model to keep within it:
    - it is how many units of copy, with and without a link, let the worst-case render
      go out as one SMS, counted as FR-CNT-10 counts: one Turkish GSM-7 part (155),
      where ç, ğ, ı, İ, ş, Ğ and Ş count 2, minus the units of the name, the link and
      the footer;
    - with the seed's longest name and the default footer and link, that is 49 units
      with a link (the rune budget is 58), which is why that SMS goes out as two parts;
    - when the name or the footer is outside the tables, no single part is possible,
      and the line is left out.
    - The 160-rune check does not change. The eval measures both forms (EVAL-01,
      EVAL-02). The user picked `one-part` from phase 1, and the app sends it
      (`campaign.AppContentForm`, D-09).
  - The check runs at preview, again on the frozen snapshot at approval, and per message
    at send (FR-SND-05).
  - At approval it counts with the longest name of the frozen snapshot (and without a
    name), for the selected channels' fields only: the email's fields
    when email is selected, the SMS when SMS is. A name that entered the audience after
    the preview can make the copy too long: then the answer is 422 `content_too_long`
    with the field problems and the new worst-case length, the transaction rolls back
    and nothing is approved (the user's decision 3A, 2026-11-30). The screen names the
    length and opens the field's edit.
- Tests: `TestSMS_RejectsBodyOver160RunesAfterRender`,
  `TestSMS_AcceptsExactly160RunesAfterRender`,
  `TestEmailSubject_RejectsOver80RunesAfterRender`,
  `TestLimits_CountRunesNotBytes`,
  `TestLimits_CountTheLongestNameAndTheNamelessRender`,
  `TestLimits_CountRealCampaignURLLength`, `TestLimits_IncludeLegalFooter`,
  `TestAudienceCount_FindsLongestNamePerChannel` (integration),
  `TestPrompt_IncludesSMSBudgetWithAndWithoutLink`,
  `TestLimits_SinglePartBudgetCountsWorstCaseRenderInUnits`,
  `TestPrompt_OnePartFormGivesSinglePartBudget`,
  `TestGeneration_RejectsTooSmallSMSBudgetBeforeCallingLLM`,
  `TestApprove_RevalidatesLimitsOnFrozenSnapshot`,
  `TestApprove_RevalidatesOnlyTheSelectedChannels` (integration), vitest
  `ApprovalPanel opens the message edit when the frozen audience makes it too long`,
  vitest `ContentEditor opens the message edit the approval asks for, once`
- Code: `internal/content/limits.go`, `internal/segment/compile.go` (the longest name),
  `internal/llm/prompts/content.go` (the two prompt forms), `internal/campaign/approve.go`
  (the check on the frozen snapshot)

**FR-CNT-04 No suffix after `{{first_name}}`.**
- Accept:
  - Rejected: an apostrophe (`'`, `’`) or a letter right after `{{first_name}}`.
  - Accepted: punctuation or whitespace after it.
  - The prompt tells the model to use the variable only as a form of address.
- Tests: `TestTemplate_RejectsSuffixAfterFirstName` (`{{first_name}}'nin`,
  `{{first_name}}’e`, `{{first_name}}ciğim`),
  `TestTemplate_AcceptsPunctuationOrSpaceAfterFirstName`
- Code: `internal/content/template.go`, `internal/llm/prompts`

**FR-CNT-05 Name normalisation, and no address without a name.**
- Accept:
  - Names are trimmed, and inner runs of white space become one space. An empty or
    whitespace-only name stays empty, and no word stands in for it (D-23, the user's
    decision 2026-11-30): the recipient gets the copy without the form of address.
  - Without a name, each `{{first_name}}` goes with what ties it to the sentence:
    - where it opens a sentence (at the start, after a line break, `.`, `!`, `?` or
      `:`), the mark that closed the address (`,` `!` `.` `:` `;` `?` or a dash) and the
      spaces go too, and the next letter becomes a capital with Turkish rules, unless its
      capital is two letters (`ß`): `{{first_name}}, sepetinde %30
      indirim seni bekliyor` -> `Sepetinde %30 indirim seni bekliyor`; a line that held
      only the name goes with its line break;
    - inside a sentence the spaces before it go, and a comma before it: `Merhaba
      {{first_name}},` -> `Merhaba,`, `senin için, {{first_name}}!` -> `senin için!`; with
      no word before it, the comma after it goes instead: `Müjde - {{first_name}},
      sepetinde` -> `Müjde - sepetinde`.
  - The rule never adds a rune. The backend (`DropName`) and the screen (`dropName`)
    share `web/src/testdata/name_vectors.json`, written by hand from the rule.
  - The preview's "Adı kayıtlı olmayana" shows the messages this way, and the edit
    field's hint says so.
  - Names are title-cased with Turkish rules: ayşe->Ayşe, ışıl->Işıl, ismail->İsmail,
    AYŞE NUR->Ayşe Nur, IŞIL->Işıl.
  - The longest name of an audience is found in SQL by `char_length(btrim(first_name))`
    inside the count query (so it stays inside NFR-SEC-06's listed functions), then
    normalised in
    Go. Normalising can only shorten a name, except for the few letters whose title case
    is longer (such as ß -> Ss); a longer name that only such a letter makes the longest
    is not found (assumption: no such name in a Turkish audience).
- Tests: `TestRenderName_TitleCasesWithTurkishRules`,
  `TestRenderName_LeavesEmptyOrWhitespaceNameEmpty`,
  `TestRenderName_DropsTheAddressWithoutAName`, vitest
  `screen drops the address without a name like the backend`
- Code: `internal/content/render.go`, `web/src/composables/useLimits.ts`

**FR-CNT-06 Links only through `{{campaign_url}}`.**
- Accept:
  - Any raw URL, domain or email address in the copy is a validation error, whether it
    came from the LLM or from a manual edit.
  - `{{campaign_url}}` is optional in both channels.
  - It renders per channel: email gets the full UTM URL (A-13), SMS gets the short
    redirect (FR-CNT-16).
- Tests: `TestContentValidate_RejectsRawURLOrDomain` (`https://…`, `www.…`, `evil.com`,
  `bit.ly/x`, `a@evil.com`),
  `TestContentValidate_AcceptsOrdinaryPunctuationAndCampaignURL`,
  `TestCampaignURL_BuiltFromConfigWithUTM`, `TestEditContent_RejectsRawURL`
- Code: `internal/content/links.go`

**FR-CNT-07 Numbers in the copy must come from the brief.**
- Accept:
  - Any percentage, money amount or date in the copy must appear in the brief after
    normalisation (A-14).
  - Both texts are read the same way, for the comparison only: NFKC (the fullwidth ％
    is %), format characters such as a zero-width space dropped, any run of whitespace
    (a no-break space pasted into the brief included) as one space, Turkish lower case,
    month names with or without Turkish letters ("Aralik"), and a two-digit year as
    20xx. The saved and sent copy is never changed (the user's rule, 2026-11-29).
  - Digits outside 0-9 that NFKC keeps (Arabic-Indic, Persian) cannot be read by the
    check, so the copy may not use them.
- Tests: `TestFacts_RejectsPercentNotInBrief` (brief 30%, copy 35%, also with extra,
  no-break or zero-width spaces, `yüzde35` and the fullwidth ％),
  `TestFacts_AcceptsSamePercentInOtherNotation` (`%30`, `30%`, `yüzde 30`),
  `TestFacts_AcceptsBriefAndCopyFactsAfterNormalisingOnlyForTheComparison`,
  `TestFacts_RejectsAmountNotInBrief`, `TestFacts_RejectsDateNotInBrief`
- Code: `internal/content/facts.go`

**FR-CNT-08 Repair loop and controlled failure (audience and content stages).**
- Accept:
  - On a validation failure, up to 3 attempts. Attempts 2 and 3 include the previous
    field-level errors.
  - A `max_tokens` truncation counts as invalid.
  - A refusal is not retried, whether a test client or the API sends it
    (`stop_reason: "refusal"`); the error is `llm_refused`, and the user sees a clear
    message without the model's words.
  - Transport errors (a connection error, 408, 409, 429, 5xx, timeout) use the SDK's
    backoff and do not use up attempts. If they outlast the SDK's retries, the stage ends
    without a repair attempt: `llm_unavailable` for a connection error, a 408, 409, 429
    or 5xx, and `llm_timeout` for a deadline (FR-LLM-03). A 4xx that rejects the request (400, 401, 403, 404: a wrong
    key, model or setting) is not retried and ends it with `llm_rejected`, since trying
    again gets the same answer until the configuration is fixed (the code tour's B1,
    2026-12-01). An error answer whose body is cut off counts by its status too (D-11).
    A cancel by the caller ends it with `canceled`.
  - When attempts run out, the error is `generation_failed`, nothing is saved, and the
    output is never used unvalidated.
  - Every attempt increments `scc_llm_attempts_total{stage,outcome,reason}`, a valid one
    as `outcome="valid", reason="none"`, so the failure rate has its denominator.
  - `invalid_json` and `schema_violation` are logged as `llm_output_anomaly` without
    content. Raw output is stored only in the attempt row.
- Tests: `TestGeneration_RetriesWithValidatorErrorsUpToThreeAttempts`,
  `TestGeneration_FailsAfterThreeInvalidAttemptsWithoutSaving`,
  `TestGeneration_DoesNotRetryRefusal`, `TestGeneration_DoesNotRetryRefusalFromTheAPI`,
  `TestGeneration_TreatsMaxTokensTruncationAsInvalid`,
  `TestGeneration_RetriesAnAnswerThatStoppedOnSchemaEnforcement`,
  `TestGeneration_TransportErrorsDoNotConsumeRepairAttempts`,
  `TestGeneration_RejectedRequestEndsWithLLMRejectedAndIsNotRetried`,
  `TestGeneration_CutOffErrorBodyCountsByItsStatus`,
  `TestGeneration_RetriesTimeoutConflictAndDroppedConnection`,
  `TestGeneration_CountsFailedAttemptsByReason`,
  `TestGeneration_LogsSchemaViolationAsAnomalyWithoutContent`,
  `TestAudienceAPI_ReturnsAttemptsUsed` (the attempt rows hold the raw output)
- Code: `internal/llm/generate.go`, `internal/llm/anthropic`, `internal/llm/llmtest`,
  `internal/campaign/audience.go` (the attempt rows),
  `internal/store/migrate/sql/0003_campaigns.sql`

**FR-CNT-09 Streaming with field-level deltas.**
- Accept:
  - SSE events: `attempt{n,of,render_context}`, `delta{field,text}`, `invalid{errors}`,
    `validated{content,content_hash}`, `failed{code,message}`, `superseded`. Each of
    `errors` is `{field, code, message}` (D-21): `message` is the repair note our
    validator writes for the model, and `code` (one of `content.Codes`, listed for both
    sides in `web/src/testdata/problem_codes.json`) is what the screen words for the
    marketer. The screen never shows `message`.
  - `render_context` arrives with every attempt, before the first delta, so the live
    counters have their inputs from the start. It holds what the worst-case render
    needs, the counters then measure the copy themselves: the longest name (empty
    when the audience has none; the nameless render needs nothing more), the sample
    link of each channel and each footer as it is appended. (The SMS budgets with and
    without a link go into the prompt, FR-CNT-03; the screen does not need them.)
  - Approval is not offered until `validated`: "Onaya geç" appears only with checked
    copy.
  - A client disconnect cancels the LLM call.
  - Progress and cancel:
    - The `attempt` event also carries the stage time limit (FR-LLM-03).
    - The status says the moment: "Mesajlar yazılıyor", from the second attempt
      "Mesajlar yeniden yazılıyor". Beside it, muted, the attempt from the second
      one on and the elapsed time against that limit, in words ("2. deneme · 1 dk 12 sn
      · en fazla 3 dakika"), so the work stays visible without reading like a log.
    - "İptal" closes the stream, so the backend cancels the LLM call. The campaign goes
      back to `audience_ready` with no content.
  - The fields arrive in a fixed order, SMS body, email subject, email body: the schema
    is sent in that order, and structured outputs keep the schema's property order (the
    structured outputs page of the Claude docs, "Property ordering",
    https://platform.claude.com/docs/en/build-with-claude/structured-outputs, checked
    2026-11-29). One call writes both channels, so they fill one after the other. The
    parser does not depend on the order.
  - The incremental parser is our own. Besides the chunk-boundary tests, a Go fuzz
    target checks it against `encoding/json` on any input split at any points: the
    fields it reports must equal the decoded strings, and it must never panic.
  - Honest failure (the user's requirement, slice 2, changed by the user after it). The
    user is never left with an empty panel or half-written copy that looks usable, and
    is never shown an error they cannot act on:
    - At `invalid`, the streamed text stays, dimmed, and the status reads "Mesajlar
      kurallara uymadı, yeniden yazılıyor" in the info tone. Each box says "Bu
      taslak kullanılmayacak.", and the legend that explains the marks of usable copy
      (muted text = added by the app) is hidden. Nothing is red and the problems are
      not listed: Claude repairs them on the next attempt, and the marketer cannot. When
      the next `attempt` starts, the fields are cleared.
    - "Yeniden üret" next to checked copy says, under the buttons, that it clears the
      saved messages (A-26: a new run clears them at once, so a failed run leaves
      none).
    - On `failed`, on "İptal", and when the stream ends without `validated` or `failed`
      (the connection broke), the partial text is cleared. The panel says what happened,
      that nothing was saved, and the next action, primary first: "Yeniden üret" (with
      "Brief'i düzenle" beside it for `generation_failed`); "Brief'i düzenle" for
      `llm_refused` (with "Yeniden üret" beside it), and alone for `sms_budget_too_small`
      and `audience_blocked`, where the same audience gives the same answer; "Güncel
      durumu yükle" for `brief_changed`, `audience_required` and `campaign_approved`,
      which loads the campaign as it is now and opens the step its status needs. For
      `llm_rejected` no action is primary: the panel says a technical problem
      occurred, that nothing was saved, and to tell the technical team ("Teknik bir
      sorun oluştu.", then "Hiçbir şey kaydedilmedi. Teknik ekibe haber verin."), and
      keeps a plain "Yeniden üret" for after the fix. The audience step says the same,
      with "Kampanya olduğu gibi kaldı." as its other failures (the user's words,
      2026-12-01, after the ux-reviewer's U1 to U3).
    - A cancel that lands after the last answer still saves nothing.
    - Each code has its own sentence, ending with a period: `generation_failed` (with
      the last attempt's problems in the marketer's words, one sentence per code, never
      the repair note), `llm_refused` (never the model's words), `llm_timeout`,
      `llm_unavailable`, `llm_rejected`, `sms_budget_too_small`, a broken connection, a
      cancel, and `superseded` (the page loads the current state).
    - A stream from the LLM that breaks after it started is not retried: the SDK
      retries a request only until its response starts (SDK v2.25.0,
      `internal/requestconfig`), and the docs say the SDK ends the stream with an error
      on an `error` event (the streaming page, "Error events",
      https://platform.claude.com/docs/en/build-with-claude/streaming, checked
      2026-12-24). The stage ends with `llm_unavailable`, like any transport error
      (FR-CNT-08).
- Tests: `TestContentStream_EmitsFieldDeltasThenValidated`,
  `TestContentStream_EmitsInvalidThenNextAttempt`,
  `TestContentStream_ClientDisconnectCancelsLLMCall`,
  `TestGeneration_CancelLeavesCampaignWithoutContent`, vitest
  `ContentEditor shows the elapsed time and the attempt in words beside the status`,
  vitest `ContentEditor fills the messages live as the recipient with the longest name gets them`,
  vitest `ContentEditor cancel stops the stream`,
  `TestIncrementalJSON_ExtractsDeltasAcrossChunkBoundaries` (escaped quotes and
  `\u` escapes split across chunks), `FuzzIncrementalJSON_MatchesEncodingJSON`, vitest
  `ContentEditor offers approval only once the copy is validated`,
  `TestContentStream_EmitsFailedWithItsCode`,
  `TestContentStream_UpstreamBreakEndsWithUnavailable`,
  `TestAnthropicAdapter_OnlyTheCallDeadlineEndsASilentStream`,
  `TestAnthropicAdapter_SendsContentSchemaInStreamOrder`, vitest
  `ContentEditor explains each failure and clears the partial text`, vitest
  `ContentEditor treats a stream that ends without a result as failed`, vitest
  `ContentEditor shows a rejected answer dimmed, not as an error, while it is rewritten`,
  vitest `ContentEditor shows what the campaign has after a newer generation supersedes it`,
  `TestGeneration_CancelAfterTheLastAnswerSavesNothing` (integration),
  `TestProblemCodes_MatchTheListTheWebAppWordsForTheMarketer`,
  `TestProblems_EveryCheckCarriesAKnownCode`, vitest
  `every content problem code has a sentence written for the marketer`
- Code: `internal/llm/jsondelta.go` (the parser, with its fuzz corpus in
  `internal/llm/testdata/fuzz`), `internal/llm/stream.go`, `internal/httpapi/sse.go`,
  `internal/campaign/content_http.go`, `internal/llm/anthropic` (the streamed call),
  `internal/content/schema.go` (the problem codes), `web/src/api/problems.ts`,
  `web/src/testdata/problem_codes.json`, `web/src/composables/useContentStream.ts`,
  `web/src/components/ContentEditor.vue`

**FR-CNT-10 Live counters and SMS segment info.**
- Accept:
  - What the screen says (the user's rule after slice 2; ui-taste "Writing for the
    marketer"): the marketer reads the cost, not the counting. "152 / 160" looked fine
    for an SMS that goes out as two messages, so:
    - the SMS leads with how many messages it goes out as for the audience's longest
      name, and says so: "En uzun isimle 2 SMS olarak gidecek." ("2 SMS olarak
      gidecek." for an audience without names), in the text colour when it is more
      than one. It is counted on one recipient and is no bound: a shorter name with
      Turkish letters can take one more part. When a recipient without a name takes
      more (a capital İ), a line of its own says so: "Adı kayıtlı olmayana 2 SMS
      olarak gidecek." An estimate for the audience is on the approval step; the exact
      count is made per message at send, and the dashboard shows it (S5, the user's
      decision 2026-12-01);
    - its "SMS ayrıntıları" holds the worst-case length against the limit ("En uzun isimle
      152 karakter, sınır 160."), why it takes more than one message, in plain words
      (Turkish letters take two characters; a character the SMS does not support), and
      that a recipient with a shorter name may get fewer; the email's holds the subject
      and body lengths against their limits;
    - the encoding names, units and parts per message are never shown;
    - the count is shown for the checked copy only, since it changes with every word
      while Claude writes;
    - in the edit field the count follows the marketer's typing (the user's decision
      2A, 2026-11-30): right under the field, not inside "SMS ayrıntıları", the SMS
      says how many messages it goes out as, why when it is more than one, which
      characters cause it when a character outside the tables does (a circumflex, an
      emoji, a typographic quote: they are the marketer's own, so the screen may quote
      them), and how many it would go out as without them. Cost never blocks a save; the
      160-rune limit does (FR-CNT-03).
    - on the approval step, the sentence above "Onayla" estimates the SMS before the
      approval is given (the user's decisions, 2026-11-30 and 2026-12-01): the people
      times the longest name's parts, said as an estimate on that name, "Onaylarsanız
      246 kişiye SMS (en uzun isimle kişi başı 2, yaklaşık 492 SMS) ve 286 kişiye birer
      e-posta ...". It is no bound, for the reason above; the exact count is made at
      send (S5).
  - The counts are of the worst-case render, the text the recipient with the longest
    name gets (the newline and the footer included). The first encoding that holds
    every character wins (S-09, accepted 2026-11-29):
    - GSM-7: the default alphabet and its extension table, 160 septets in one part and
      153 per part when split; an extension character counts 2;
    - Turkish GSM-7: the default alphabet and the Turkish single shift table, 155 and
      149; ç, ğ, ı, İ, ş, Ğ, Ş and the extension characters count 2;
    - UCS-2: 70 and 67 UTF-16 code units; a character above U+FFFF counts 2.
  - A character never straddles two parts (an escape and its character, a surrogate
    pair), as phones split them, so the count can be one more than units / per part.
  - ö, ü, Ö, Ü and Ç are in the default alphabet. â, î, û, Â, Î and Û are in no table
    and force UCS-2 (§13).
  - Go and the frontend share one vector file, `web/src/testdata/limits_vectors.json`
    (under `web/`, since the frontend's test image holds only that directory). It pins
    these cases, and screen cases from a copy and a render context to the length,
    encoding and parts. Its expected values come from the tables, not from either
    implementation.
  - The info is informational: the 160-rune limit (CASE) is the check, and the backend
    validation is the authority. A recipient with a shorter name may need fewer parts,
    and a name outside the tables makes that recipient's SMS UCS-2.
- Tests: `TestSMSSegments_GSM7SingleAndConcatenated`,
  `TestSMSSegments_TurkishLettersUseTurkishSingleShift`, `TestSMSSegments_UmlautsStayGSM7`,
  `TestSMSSegments_ExtensionCharsCountTwo`, `TestSMSSegments_CircumflexForcesUCS2`,
  `TestSMSSegments_CharacterNeverStraddlesTwoParts`,
  `TestSMSSegments_MatchSharedLimitVectors`,
  `TestSMSSegments_CountTheWorstCaseRenderLikeTheScreen`,
  vitest `counter matches shared limit vectors`,
  vitest `ContentEditor shows the SMS parts the shared vectors expect`,
  vitest `MessageEdit shows the SMS cost and the characters that cause it while the marketer types`,
  vitest `ApprovalPanel estimates the SMS the approval sends on the longest name before it is given`
- Code: `internal/content/sms.go`, `internal/content/limits.go` (`SMSParts`),
  `web/src/composables/useLimits.ts` (`smsCost`, `smsCostReasons`, `smsPartsSentence`),
  `web/src/components/ContentMessages.vue`, `web/src/components/MessageEdit.vue`,
  `web/src/components/ApprovalPanel.vue` (`smsSentence`), `web/src/testdata/limits_vectors.json`

**FR-CNT-11 Manual edits use the same validator.**
- Accept:
  - `PUT content` carries `base_content_hash` and runs the generation validator, except
    rule A (FR-CNT-17), which binds generated copy only (the user's decision,
    2026-11-29): a marketer may write "hâlâ" or a typographic quote, and the SMS part
    line shows what it costs.
  - Invalid -> 422 `invalid_content` with the field problems (`details.errors`, each
    `{field, code}`), and nothing is saved. Valid -> a new hash.
  - A stale base hash -> 409 `content_changed` with the current content. After approval
    -> 409 `campaign_approved`. A campaign with no copy -> 409 `content_required`.
  - On a 409 `content_changed` the screen shows the current copy and says the change
    was not saved. Its status then names no save, since the copy shown may hold
    someone else's edit (the ux-reviewer's U1, `11b-copy-and-docs`).
  - A saved edit marks the copy as edited, until a new generation replaces it:
    - the label reads "Yapay zekâ ile hazırlandı, elle düzenlendi";
    - "Neler kontrol edildi?" leaves out rule A, which an edit does not run;
    - "Yeniden üret" asks first, since it deletes the edit (A-26).
  - The screen words each problem from its code, in the present tense and to the
    marketer ("SMS 160 karakteri aşıyor."), under its field (D-21).
- Tests: `TestEditContent_RunsSameValidatorAsGeneration`,
  `TestEditContent_AcceptsValidEditWithNewHash`, `TestEditContent_RejectsInvalidEditWithoutSaving`,
  `TestEditContent_StaleBaseHashReturns409`,
  `TestEditContent_ParallelEditsWithSameBaseHashOnlyOneWins` (integration),
  `TestEditContent_RejectedAfterApproval`, `TestEditContent_MarksCopyEditedUntilRegenerated`,
  `TestEditContent_RejectsCampaignWithoutCopy`,
  vitest `MessageEdit shows each problem under its field in the marketer's words`,
  vitest `ContentEditor asks before regenerating edited messages`, vitest
  `ContentEditor never says an edit was saved when the copy changed elsewhere`
- Code: `internal/campaign/edit.go`, `internal/content`, `web/src/components/MessageEdit.vue`,
  `web/src/api/problems.ts` (`EDIT_PROBLEM_SENTENCES`), `web/src/components/ContentEditor.vue`

**FR-CNT-12 A new generation supersedes the running one.**
- Accept:
  - A new generation cancels the previous LLM call. A result is stored only if its
    `generation_id` is still current.
  - The old stream gets `superseded`.
  - With N parallel starts, exactly one content set remains current.
- Tests: `TestGeneration_NewRequestCancelsPreviousAndDiscardsStaleResult`,
  `TestGeneration_ParallelStartsLeaveExactlyOneCurrentContent` (integration)
- Code: `internal/campaign/content.go` (the claim, the run and the guarded save),
  `internal/store/migrate/sql/0004_content.sql` (`content_generation_id`), `internal/llm`

**FR-CNT-13 LLM and user text renders as plain text.**
- Accept:
  - No `v-html`, `innerHTML` or similar; eslint `vue/no-v-html` is at error level.
  - A `<script>` in the copy renders literally.
  - The font draws no ligatures, so the screen shows the characters that are sent:
    Geist would draw the footer's "->" as one arrow, which the SMS does not hold.
  - The message shows as the recipient gets it (the user's rule after slice 2): the
    variables rendered with the audience's longest name (the name every count refers
    to, and the screen says so) and the sample link, the legal footer appended. What
    the app adds is marked (the name and link dotted-underlined, the footer muted), and
    the email's subject stands apart from its body. The raw template with
    `{{first_name}}` shows only in the edit field (slice 4), which replaces the box
    while it is open, so the template and its preview are never on screen together.
    While Claude writes, a placeholder cut in the middle ("{{first_na") is held back
    until complete.
  - A switch above the messages renders them for the longest name or for a recipient
    without a name, without the form of address (FR-CNT-05), so the marketer can read
    both (§4.1 step 4).
  - One line above the boxes says what the marks mean, showing the mark it names:
    "Altı çizili ve gri yerleri uygulama ekler.", short enough for one line on a phone
    (the user's decision 2026-11-30: the three-line legend repeated on three screens).
    It is hidden while a message is in its edit field, which has no marks. For an
    audience without names it starts with "Kitlede kayıtlı isim yok, mesajlar hitapsız
    gider." Where the link comes from is in "SMS ayrıntıları".
- Tests: vitest `ContentPreview renders markup as literal text`, vitest
  `copy renders without ligatures so the screen shows the characters sent`, vitest
  `ContentEditor fills the messages live as the recipient with the longest name gets them`,
  vitest `ContentEditor renders the messages without the address when the marketer picks a recipient without a name`.
  Proof: `web/eslint.config.js#vue/no-v-html`
- Code: `web/src/components/ContentPreview.vue`, `web/src/components/ContentMessages.vue`
  (the recipient switch), `web/src/composables/useLimits.ts` (`segments`),
  `web/src/styles/base.css`

**FR-CNT-14 Legal footer on every commercial message.**
- Why:
  - Under Yönetmelik 9(4), every commercial message must offer a free, easy opt-out on
    the same channel.
  - Under 8(3), an SMS must carry the sender's identity (the MERSİS number for a
    merchant).
  - Source:
    https://mevzuat.gov.tr/anasayfa/MevzuatFihristDetayIframe?MevzuatNo=20914&MevzuatTertip=5&MevzuatTur=7
- Accept:
  - The backend appends a configured footer after a newline:
    - SMS: the ret instruction and the MERSİS number.
    - Email: first the sender's name (`SENDER_NAME`) after a blank line, as the
      signature, then the sender identity and the unsubscribe link (FR-CNT-15). The
      user's decision, 2026-11-30: the copy ended in "Sevgiler" with no sender, so the
      system signs every email, and the content prompt asks the model for no closing
      or signature of its own.
  - The LLM never writes the footer, and the footer is not editable in the UI.
  - Footer config values are obviously fake (A-39).
  - The footer appears in every rendered message and counts toward the limits.
  - Startup fails if the SMS footer + SMS link leave fewer than 60 runes for the name and
    the copy (§4.5).
- Tests: `TestRender_AppendsLegalFooterToEverySMSAndEmail`,
  `TestRender_SignsEveryEmailWithTheSenderAboveTheLegalFooter`,
  `TestLimits_IncludeLegalFooter`, `TestConfig_DefaultFooterValuesAreObviousPlaceholders`,
  `TestConfig_RejectsSMSConfigLeavingUnder60RunesForCopy`,
  `TestConfig_RejectsFooterWithControlCharactersOrBraces`,
  `TestConfig_RejectsSenderNameThatIsLongOrNotOneLine`
- Code: `internal/content/footer.go`, `internal/config`

**FR-CNT-15 The email unsubscribe link works.**
- Why GET only asks (the user's decision, 2026-11-30): mail software and link scanners
  fetch links on their own, and a GET that revoked consent would unsubscribe people
  who never clicked; RFC 8058 was written for exactly that ("mail software sometimes
  fetches URLs in mail header fields, and thereby accidentally triggers
  unsubscriptions"). Gmail and Yahoo ask bulk senders of marketing mail for its
  one-click form, the two headers below (§13).
- Accept:
  - At approval, each email delivery gets a random fixed-length token, so the link
    length is constant.
  - `GET /api/unsubscribe/{token}` changes nothing: it returns a plain Turkish page that
    says which list the person leaves and has one button, "Listeden çık", a form that
    POSTs to the same URL.
  - `POST /api/unsubscribe/{token}` revokes that user's email consent, is idempotent,
    and answers 200 with a plain confirmation page, never a redirect. It takes the
    page's form and the RFC 8058 one-click request alike (a body of
    `List-Unsubscribe=One-Click`, as `multipart/form-data` or
    `application/x-www-form-urlencoded`), and needs no cookie, session or other context.
  - An unknown token -> 404 on both, with no information leak.
  - The pages have the app's look (`web/src/styles/recipient.css`, served as
    `/assets/recipient.css`) and show the address masked ("u***@example.com"); the page
    for an unknown link gives the one next step. The sender's name (`SENDER_NAME`, the
    name that signs the emails) opens them, prominent; the question or the answer
    stands in the middle of the page; the sender's legal identity closes them, quiet.
    Titles are headings without a period, unless they ask, and the text speaks the
    customer's words ("bu listeden e-posta", not "kampanya") (the user's decisions,
    2026-11-30). The one next step on the page for an unknown link is at body size and
    points to the link in the latest email from the sender, which works whether the link
    was cut or is no longer used; a no-break space keeps "MERSİS" on one line with its
    number (the ux-reviewer's U11, U12).
  - Every email names the link twice: in the body's footer (FR-CNT-14), and in the
    headers `List-Unsubscribe: <{link}>` and `List-Unsubscribe-Post:
    List-Unsubscribe=One-Click` (RFC 8058 §3.1), which S5 puts in the provider payload
    (FR-SND-03).
  - RFC 8058 needs an HTTPS link: with `APP_ENV=production`, a `PUBLIC_BASE_URL` that
    is not https fails startup. The local default stays `http://localhost:8080`.
  - The DKIM signature that must cover both headers (RFC 8058 §4) is the sending
    provider's work; the mock provider signs nothing (§2.2).
  - A revocation during a send makes the user's remaining email deliveries
    `skipped_no_consent` (FR-SND-04).
- Tests: `TestUnsubscribe_GetShowsConfirmationWithoutRevoking`,
  `TestUnsubscribe_PostRevokesEmailConsentIdempotently`,
  `TestUnsubscribe_OneClickPostRevokesWithoutRedirect`,
  `TestUnsubscribe_UnknownTokenReturns404`, `TestUnsubscribeHeaders_FollowRFC8058`,
  `TestConfig_RejectsPlainHTTPPublicBaseURLInProduction`,
  `TestSend_UnsubscribeDuringSendSkipsRemainingEmail` (integration)
- Code: `internal/campaign/unsubscribe.go`, `internal/content/links.go` (the headers),
  `internal/httpapi`, `internal/sender/payload.go` (the headers in the payload)

**FR-CNT-16 Short SMS link with a server-side redirect.**
- Why: the full UTM URL is 143 runes with a UUID, which does not fit (§4.5). This is a
  minimal internal redirect for our own campaigns. Third-party shorteners stay out of
  scope.
- Accept:
  - At approval each campaign gets a random 8-character base62 code, unique, for SMS.
  - `{{campaign_url}}` in SMS renders as `{PUBLIC_BASE_URL}/r/{code}`.
  - `GET /r/{code}` returns a 302 to the full UTM URL with `utm_medium=sms`.
  - An unknown code -> 404.
  - The validator counts the real short-link length.
  - **No open redirect:**
    - The target is only the link stored on the campaign row, built at approval from
      `CAMPAIGN_BASE_URL`.
    - No query parameter, header, path segment or LLM/brief text can change the target.
    - `CAMPAIGN_BASE_URL` is validated at startup: http(s), host only, no userinfo.
- Tests: `TestShortLink_RedirectsToFullUTMURLForSMS`, `TestShortLink_UnknownCodeReturns404`,
  `TestRender_SMSUsesShortLinkEmailUsesFullURL`,
  `TestShortLink_IgnoresTargetInQueryOrHeaders` (`/r/{code}?url=https://evil.com`,
  `?next=`, `Referer`), `TestShortLink_TargetHostIsAlwaysCampaignBaseURL`,
  `TestConfig_RejectsInvalidCampaignBaseURL`
- Code: `internal/campaign/shortlink.go`, `internal/campaign/approve.go` (`claimCode`
  builds the stored target), `internal/httpapi`

**FR-CNT-17 Generated copy keeps to cheap, plain characters (rule A, D-19).**
- Why: one â, typographic quote or ₺ turns a whole SMS into UCS-2 (FR-CNT-10): a
  147-rune SMS with one "hâlâ" takes 3 parts where 1 would do. The user wants the model
  to write "kar", "hala" and "adet" without the circumflex, names untouched, and the
  eval to count it (2026-11-29).
- Accept:
  - The SMS has no character outside the GSM-7 default alphabet and the Turkish single
    shift table (FR-CNT-10), names from the brief included. It is checked rune by rune
    as written, so a decomposed letter counts too.
  - The email subject and body have no word with a circumflex (â, î, û, or a letter
    with U+0302) unless the brief writes the same word, such as a brand or a person's
    name. Words are compared after NFC and Turkish lower-casing; a word is a run of
    letters and combining marks, so an apostrophe ends it.
  - A breach is a rule error that goes to repair like the other checks (D-03). The
    message names the kind of character and the count and says how to fix it; it never
    quotes the copy.
  - It binds generated copy only: `campaign.contentValidator` runs it and
    `content.Validate` does not, so a marketer's edit may write either (FR-CNT-11).
  - The content prompt states the rule. The demo LLM's copy passes it.
  - `LEGAL_SMS_FOOTER`, which the backend puts into every SMS, must fit the same
    tables, or startup fails (the user's decision, 2026-11-29).
  - The check counts per field, so the eval can count first attempts (EVAL-02).
- Tests: `TestCharacters_AcceptsTurkishLettersAndPlainPunctuationInSMS`,
  `TestCharacters_RejectsCircumflexInSMSEvenWhenTheBriefWritesIt`,
  `TestCharacters_RejectsTypographicPunctuationAndSymbolsInSMS`,
  `TestCharacters_RejectsCircumflexWordsTheBriefDoesNotWriteInEmail`,
  `TestCharacters_AcceptsCircumflexWordsTheBriefWritesInEmail`,
  `TestCharacters_RejectsWithoutQuotingTheCopy`,
  `TestCharacters_RejectsEachKindInAMessageShortEnoughForTheRepairNotice`,
  `TestCharacters_AcceptsSMSExactlyWhenTheSharedVectorsAvoidUCS2`,
  `TestGeneration_RejectsCircumflexThatManualEditValidationAccepts` (integration),
  `TestConfig_RejectsSMSFooterOutsideSMSTables`,
  `TestMockLLM_DemoContentPassesEveryCheck`
- Code: `internal/content/characters.go`, `internal/content/sms.go` (`InSMSTables`),
  `internal/campaign/content.go` (`contentValidator`), `internal/llm/prompts/content.go`,
  `internal/config/config.go`

**FR-CNT-18 The copy reads like marketing: benefit first, one action, everyday words.**
- Why (the user, 2026-11-30, reading the demo's and the eval's copy): the benefit came
  last ("sepetindeki ürünler seni bekliyor, %30 indirim"), the link stood there with no
  action before it, suffix-stacked words ("sepetindekilerde") cost reading effort, the
  email said "bu kampanyada", our word and not the customer's, and it closed with
  "Sevgiler" and no sender. The fix is general principles, not rules for the cases:
  the user's points, real marketing SMS the user collected and published SMS guidance
  agree on them (§13, "Marketing SMS copy").
- Accept:
  - The content prompt states, in general words and with no case's sentence or number:
    - the benefit first, right after the form of address, since a phone shows only
      the first words; conditions after it, in the email rather than the SMS;
    - one action per message, a verb in the imperative right before the link ("the
      verb, a colon, then the link"), not a "you may" form, a verbless phrase or only a
      warning not to miss it; one link;
    - short, everyday words: two short words before one suffix-stacked word, short
      sentences, each thing said once;
    - correct grammar in every sentence: each case suffix as its verb asks, every
      sentence (the subject too) grammatical on its own (the user's point, 2026-12-01,
      after "sepetine %30 indirim seni bekliyor" in a subject; no word pattern in the
      prompt). It says grammar only, and that spelling follows rule A: worded as
      "correct Turkish", it made the model write TDK's "hâlâ", which rule A refuses (4
      of 26 first answers, `eval/results/2026-11-30-copy-content-opus-low-2.md`);
    - the customer's words: no word for the marketer's work (kampanya, segment, hedef
      kitle, dönüşüm);
    - no capitals for shouting, at most one exclamation mark;
    - no closing or signature in the email, which the system signs (FR-CNT-14), and no
      shop or brand the brief does not name;
    - the name may be removed (FR-CNT-05), so every sentence must read right without
      it, in one form of address.
  - The demo LLM writes to the same principles, with only the brief's facts: for the
    CASE sample, which gives a discount and no date or amount, no date and no amount.
  - The eval measures the action before the link (EVAL-02); nothing checks or blocks
    the principles, which are style.
- Tests: `TestPrompt_StatesTheCopyPrinciplesInGeneralWords`,
  `TestMockLLM_DemoCopyLeadsWithTheBenefitAndEndsWithAnAction`,
  `TestEvalAction_FindsAnImperativeVerbRightBeforeTheLink`,
  `TestEvalAction_TheVerbListIsNotInThePrompt`
- Code: `internal/llm/prompts/content.go`, `internal/llm/mock/content.go`,
  `internal/eval/action.go`

### 6.4 Approval (FR-APR)
**FR-APR-01 The approval record.**
- Accept:
  - Approval requires `content_ready`, a `content_hash` and a non-empty channel subset.
  - It stores the content hash, rule hash, `approved_at`, channels, preview counts and
    frozen counts, and the approved copy and rule themselves, read inside the approval
    transaction, and for a scheduled send its `send_at` (B-1). The sender renders from
    this record (S5), so what goes out is what was approved, whatever happens to the
    campaign row.
  - What was approved cannot change (the user's rule, 2026-11-30): the API answers 409
    to an edit of the brief or the copy and to a new audience or generation, and a
    database trigger refuses a change to the brief, the rule or the copy of an approved
    campaign, so a bug in a later slice cannot either.
  - After approval the audience and content views show the frozen counts and count the
    worst case with the longest name among the frozen recipients, read now as the send
    reads it (FR-SND-05); the audience is never counted live again.
  - A frozen total of 0 -> 422 `empty_audience`.
- Tests: `TestApprove_RecordsHashesTimeChannelsAndCounts`,
  `TestApprove_RejectsWithoutValidatedContent`, `TestApprove_RejectsEmptyChannelSelection`,
  `TestApprove_RejectsEmptyFrozenAudience`,
  `TestApprove_DatabaseRefusesChangesToAnApprovedCampaign`,
  `TestApprove_ViewsShowTheFrozenAudienceAfterApproval` (integration)
- Code: `internal/campaign/approve.go`, `internal/store/migrate/sql/0005_approval.sql`
  (the record and the guard triggers), `0006_approval_delete_guard.sql` (no delete)

**FR-APR-02 The audience is frozen at approval, in one transaction.**
- Accept:
  - The rule re-runs with `now` = approval time, and the consent filter is applied.
  - Snapshot rows are unique on (campaign, user, channel), and deliveries are enqueued in
    the same transaction.
  - If anything fails, nothing persists.
  - A user who matches the rule only after approval is never added.
- Tests: `TestApprove_FreezesAudienceAtApprovalTime`,
  `TestApprove_SnapshotAndQueueAreAtomic`,
  `TestFreezeQuery_RunsTheCountsConditionsWithEveryValueBound`,
  `TestSend_UserMatchingAfterApprovalIsNotAdded` (integration)
- Code: `internal/campaign/approve.go`, `internal/segment/compile.go` (`FreezeAudience`),
  `internal/sender/send_test.go` (the send's test)

**FR-APR-03 Approval is idempotent and reports conflicts.**
- Accept:
  - The same hash again -> 200 with the same approval; for a scheduled send also the same
    `send_at`, and the same hash with another time is a 409 (B-1).
  - A different hash or a wrong state -> 409 with the current state and content.
  - 20 parallel approvals -> the snapshot is written once, and every 200 response
    carries the same approval id.
- Tests: `TestApprove_ParallelRequestsWriteSnapshotOnceAndReturnSameApproval`,
  `TestApprove_RepeatWithSameHashReturnsSameApproval`,
  `TestApprove_StaleHashReturns409WithCurrentContent` (integration), vitest
  `ApprovalPanel shows current content on 409`, vitest
  `ApprovalPanel reloads when the campaign is no longer waiting for approval`
- Code: `internal/campaign/approve.go`, `web/src/components/ApprovalPanel.vue`

**FR-APR-04 Nothing is sent without approval.**
- Accept:
  - Deliveries are created only by the approval transaction, and no endpoint enqueues
    otherwise.
  - The worker only claims deliveries whose campaign has an approval row.
- Tests: `TestWorker_IgnoresDeliveriesWithoutApproval`,
  `TestRoutes_NoEndpointEnqueuesWithoutApproval`
- Code: `internal/queue/queue.go` (the claim joins the approval),
  `internal/store/migrate/sql/0005_approval.sql` (a delivery references its approval),
  `internal/campaign/http.go` (the routes; the test reads them from there)

**FR-APR-05 The approved audience can narrow but not widen.**
- Accept:
  - The approve request carries the per-channel preview counts the marketer saw.
  - If any selected channel's frozen count is larger -> 409 `audience_changed` with the
    new counts. The transaction rolls back and nothing is enqueued. The UI shows both
    counts and asks for approval again.
  - If every frozen count is smaller or equal, approval passes. Both counts are stored,
    returned and shown.
  - Exact equality is not required, because the rolling window moves continuously.
- Tests: `TestApprove_LargerFrozenCountReturns409AndEnqueuesNothing`,
  `TestApprove_SmallerOrEqualFrozenCountPassesAndStoresBoth`, vitest
  `ApprovalSummary asks again on audience_changed and shows both counts`, vitest
  `ApprovalPanel asks again with both counts when the audience grew`
- Code: `internal/campaign/approve.go`, `web/src/components/ApprovalSummary.vue`,
  `web/src/components/ApprovalPanel.vue`

### 6.5 Sending (FR-SND)
**FR-SND-01 Postgres queue with SKIP LOCKED and leases, behind a `Queue` interface.**
- Accept:
  - 10 concurrent workers over 5,000 deliveries: no delivery is leased by two workers at
    once.
  - An expired lease is reclaimed.
  - `next_attempt_at` is respected.
  - A claim takes a batch of one channel (D-24, the user's choice, 2026-12-01): at most
    the number asked for, which the worker keeps to about one second of work at the
    channel's rate and to its free call slots, and nothing for a paused channel.
  - Every claim carries a lease token. A row that was reclaimed refuses a write with the
    old token, so a worker whose lease ran out cannot record a result over the new
    holder's.
  - A claim counts no attempt: the sender counts one in a write of its own right before
    the call (A-19). A claimed row the worker did not send (the channel paused, the
    worker is stopping) goes back to `queued` with no attempt counted.
- Tests: `TestQueue_ConcurrentWorkersNeverHoldSameDelivery`,
  `TestQueue_ExpiredLeaseIsReclaimed`, `TestQueue_DoesNotClaimBeforeNextAttemptAt`,
  `TestQueue_ClaimTakesAtMostTheBatchOfOneChannel`,
  `TestQueue_ReclaimedDeliveryRefusesTheOldLease`,
  `TestQueue_ReleaseReturnsUnsentDeliveriesWithoutAnAttempt` (integration)
- Code: `internal/queue/queue.go`, `internal/store/migrate/sql/0007_send.sql`

**FR-SND-02 At most 100 messages per second per channel, across all workers.**
- Accept:
  - The sender's dispatch log has at most 100 per channel in any sliding 1 s window.
  - Each channel is limited on its own.
  - The mock's own limit (FR-MCK-02) checks this independently. With random failures
    off, a 1,000-per-channel run gets zero rate-limit 429s from the mock and sustains at
    least 90/s per channel.
  - "Across all workers": the limiter lives in the process, so only one worker sends at
    a time. It holds a Postgres advisory lock while it sends; another worker on the
    same database stands by and takes over when the first stops or loses its lock
    connection (D-01, the code tour's B4, 2026-12-01).
- Tests: `TestRateLimiter_NeverExceedsRatePerChannel` (fake clock),
  `TestSend_DispatchLogAtMost100PerChannelInAnySlidingSecond`,
  `TestSend_ChannelsAreLimitedIndependently`,
  `TestSend_NoRateLimit429sAndAtLeast90PerSecondWithoutFailures` (integration),
  `TestSend_SecondWorkerSendsNothingWhileTheFirstHoldsTheLock`,
  `TestSend_StandbyWorkerTakesOverWhenTheSenderStops`,
  `TestSend_WorkerThatLosesTheLockStopsSendingUntilItTakesItAgain`
- Code: `internal/sender/ratelimit.go`, `internal/sender/sender.go` (the dispatcher),
  `internal/sender/lock.go` (the send lock)

**FR-SND-03 Every attempt carries the idempotency key and the same payload.**
- Accept:
  - The key is stable per (campaign, user, channel).
  - The payload is rendered and stored at the first attempt; retries reuse it.
  - The provider adapter owns the strategy, and the worker does not depend on it.
  - With "accept then drop" injected, the mock's delivery count for that key is 1.
  - The payload marks its language as `tr` (`"language": "tr"`, the plain-text
    counterpart of an HTML `lang`; the user's choice in slice 2, since email stays plain
    text, §2.2).
  - An email payload carries the one-click unsubscribe headers of its delivery's token,
    `List-Unsubscribe` and `List-Unsubscribe-Post` (FR-CNT-15).
  - One request carries one message (D-24): the key is the message's own, so a retry of
    one message never changes what another request carried.
  - The HTTP client never sends a request again on its own (net/http would, for a POST
    with an `Idempotency-Key` on a reused connection): every resend is the sender's,
    counted, backed off and rate-limited (the slice-reviewer's finding 3).
  - The sender's identity (A-43): an SMS payload names `SMS_SENDER_ID` as its sender
    (D-25); an email payload is from `SENDER_NAME` at `EMAIL_FROM_ADDRESS`.
- Tests: `TestIdempotencyKey_StableForSameCampaignUserChannel`,
  `TestSend_RetryReusesKeyAndPayload`, `TestSend_AcceptThenDropDoesNotDeliverTwice`,
  `TestProviderPayload_MarksLanguageTr`, `TestProviderPayload_EmailCarriesOneClickUnsubscribeHeaders`,
  `TestProviderPayload_SMSCarriesTheSenderID`,
  `TestProviderPayload_EmailIsFromTheSenderNameAndAddress`,
  `TestConfig_AcceptsAnAlphanumericSMSSenderID`,
  `TestConfig_RejectsSMSSenderIDOutsideTheAlphanumericRules`,
  `TestConfig_RejectsEmailFromAddressThatIsNotOnePlainAddress`,
  `TestProvider_DroppedAnswerOnAWarmConnectionIsNotResentByTheClient`
- Code: `internal/sender/payload.go`, `internal/sender/store.go` (the stored payload),
  `internal/provider/provider.go`, `internal/mockprovider` (the dedupe), `internal/config`

**FR-SND-04 Consent is checked again on every attempt.**
- Accept:
  - Revoked consent -> `skipped_no_consent`, a terminal state that is not `failed`.
    This includes consent revoked between retries.
  - After an attempt whose outcome is unknown, revoked consent ends the delivery
    `unknown`, not `skipped_no_consent`: that attempt may have gone out (FR-SND-06).
  - Consent is read right before each provider call, not at the claim (A-18): a batch
    claim must not widen the gap between the check and the call.
- Tests: `TestSend_ConsentRevokedAfterApprovalIsSkippedNoConsent`,
  `TestSend_ConsentRevokedBetweenRetriesIsSkipped`,
  `TestSend_ConsentRevokedAfterClaimIsSkipped`,
  `TestSend_ConsentRevokedAfterAnUnknownOutcomeEndsUnknown`
- Code: `internal/sender/store.go` (`prepare`)

**FR-SND-05 Per-message render check at send.**
- Accept:
  - A render over the limit (for example, a name changed after approval) ->
    `failed_validation`. It is permanent, never retried and never truncated.
  - The message is rendered from the approval record (FR-APR-01) with the recipient's
    name as it is now.
  - Each SMS is counted in parts (FR-CNT-10's count) on the text that goes out, when
    its payload is stored, and the count is kept on its delivery (the user's decision,
    2026-12-01). The SMS that went out are the parts of the accepted ones (FR-SND-09).
- Tests: `TestSend_RenderOverLimitBecomesFailedValidationWithoutRetry`,
  `TestSend_RecordsTheSMSPartsOfEachMessageAsSent`, `TestBuild_RenderOverLimitIsAProblemNotACut`
- Code: `internal/sender/payload.go`, `internal/sender/store.go`, `internal/content`

**FR-SND-06 Retry policy.**
- Accept:
  - Classification: 2xx -> `accepted`. Any 4xx other than 408 and 429 -> `failed`
    (permanent). 408, 5xx and a provider that could not be reached (the connection was
    never made) -> retry. A timeout or a connection that closed after the request left
    -> retry with the outcome unknown: the provider may have taken the message. 429 ->
    rate-limited retry.
  - Every provider call has the A-19 timeout: a call to a server that accepts the
    connection and never answers ends as a timeout error, which is then retried. This
    test comes in slice 5 with the provider adapter (NFR-REL-01).
  - Backoff: exponential, 1 s doubling to a 30 s cap, full jitter.
  - Retryable errors get at most 5 attempts, then `failed` with the last reason.
  - An unknown outcome stays unknown until an answer settles it (a 2xx or a 4xx; a 5xx
    or a 429 does not). When the last of the 5 leaves it unknown, one confirming call
    with the same key and payload follows: a provider that took the message answers
    with its original result, and the delivery ends `accepted`. If that call too ends
    without an answer, the delivery ends `unknown`, never `failed` (D-05, the
    slice-reviewer's findings 1 and 4, the user's decision, 2026-12-01).
  - An attempt is counted when its call is about to start, in a write of its own (A-19),
    so a worker that keeps dying on one delivery runs its attempts out: past the
    confirming call the delivery ends `unknown` or `failed` without another call.
  - 429 has its own cap of 20 and does not use the 5.
  - The worker never sleeps on a delivery: the job returns with `next_attempt_at`.
- Tests: `TestRetry_ClassifiesProviderResponses`,
  `TestProvider_CallToStalledServerTimesOut`,
  `TestRetry_BackoffIsExponentialWithFullJitterCapped`,
  `TestRetry_FailsAfterFiveAttemptsWithLastReason`,
  `TestRetry_429UsesSeparateCap`, `TestWorker_ProcessesOtherWorkWhileDeliveryWaits`,
  `TestProvider_ReportsStatusRetryAfterAndMessageID`,
  `TestRetry_UnknownOutcomeOnTheLastAttemptGetsOneConfirmingCall`,
  `TestRetry_OutcomeStillUnknownAfterTheConfirmingCallEndsUnknown`
- Code: `internal/sender/retry.go`, `internal/sender/sender.go` (`process`),
  `internal/sender/store.go` (`prepare`: the count, the caps, the confirming call),
  `internal/store/migrate/sql/0008_unknown_outcome.sql`, `internal/provider/provider.go`
  (the call timeout)

**FR-SND-07 A 429 pauses the whole channel.**
- Accept:
  - The channel pauses for Retry-After, or for the backoff if the header is missing.
  - Other channels are not affected.
  - While paused the channel claims nothing, and its claimed rows that were not sent go
    back to the queue without an attempt (FR-SND-01).
  - The worker records the pause, and the dashboard shows it (FR-OBS-01, S7; moved
    there when S6 merged into S5, 2026-12-01).
- Tests: `TestSend_429PausesWholeChannelForRetryAfter`, `TestSend_429OnSMSDoesNotPauseEmail`
- Code: `internal/sender/sender.go`, `internal/sender/ratelimit.go`, `internal/sender/store.go`
  (`channel_state`)

**FR-SND-08 Crash recovery without duplicates.**
- Accept: if the worker is killed after the provider accepts but before the DB write,
  the delivery is reclaimed after lease expiry, it ends `accepted`, and the mock's count
  for its key is 1. This holds on the last allowed attempt too: the next worker makes
  the confirming call (FR-SND-06).
- Tests: `TestSend_WorkerCrashAfterAcceptRecoversWithoutDuplicate`,
  `TestSend_CrashAfterAcceptOnTheLastAttemptEndsAccepted` (integration)
- Code: `internal/queue/queue.go` (the lease token), `internal/sender/sender.go`

**FR-SND-09 Campaign completion.**
- Accept:
  - The first claim sets `sending`. When every delivery is terminal, the campaign is
    `completed`, even when the last two finish at the same moment.
  - The terminal counts add up to the frozen total.
  - `GET /api/campaigns/{id}/stats` gives, per channel, the frozen total, the count in
    each delivery state (`unknown` included, shown apart: "sonucu bilinmiyor"), and for SMS the parts of the accepted messages (FR-SND-05); and
    the times the screen states the send with: when it was approved, when a message was
    last accepted, and when it completed; for a scheduled send also when it starts and
    when it was cancelled, with each channel's cancelled count (B-1).
  - The "Gönderim" step (the user's decision, 2026-12-01): while the campaign sends it
    shows one line of progress; when it is completed it shows the outcome per channel,
    each failure kind apart, and how many SMS went out. Slice 5 asked for the state
    every 2 s; slice 7 makes the step the dashboard, which follows the event stream
    instead (FR-OBS-01).
  - The outcome of a channel is one line with the approved people, how many got the
    message (for SMS with the SMS that went out) and how many did not: "SMS: onaylanan
    246 kişiden 240 kişiye 251 SMS gönderildi, 6 kişiye gönderilmedi." The approval
    record below it keeps only its time, and both counts of a channel the approval
    counted again (FR-APR-05), so the frozen counts are printed once (the user's
    decision on the ux-reviewer's U2, 2026-12-01). A send where, in a channel, more did
    not get the message than got it says "Tamamlandı" in the warning tone, not as a
    plain success (U11).
  - Every state has a status word, a time and a sentence, and the time moves only when
    the send does (how long it has waited since approval, since a message last went out,
    or when it completed), so a stalled send shows; when the state cannot be fetched,
    the screen says so, keeps the last numbers with their age, and says the send goes on
    (the ux-reviewer's U3 and U4, 08-send). The waits are counted on the server's clock
    (the answer carries `now`).
  - When messages wait and none has gone out for a minute (since approval, or since the
    last accepted message), the status reads "Bekliyor" in the warning tone and says that
    the waiting messages are not lost (the ux-reviewer's U18, the user's decision,
    2026-12-01). The worker's heartbeat and the messages ahead in the queue (FR-OBS-01,
    slice 7) tell a stalled send from one queued behind other campaigns.
- Tests: `TestCampaign_CompletesWhenAllDeliveriesTerminal`,
  `TestCampaign_FinalCountsSumToFrozenAudience`,
  `TestCampaignStats_SMSSentIsThePartsOfAcceptedMessages` (integration), vitest
  `Dashboard shows one line of progress while the campaign sends`, vitest
  `Dashboard shows the outcome per channel and the SMS that went out`, vitest
  `Dashboard says the send goes on when its state cannot be read`, vitest
  `Dashboard warns when most of a channel did not go out`, vitest
  `Dashboard says when the send has stalled`
- Code: `internal/sender/store.go` (`completeSQL`), `internal/queue/queue.go` (the first claim),
  `internal/campaign/stats.go`, `web/src/components/SendDashboard.vue`,
  `web/src/composables/useSendStream.ts`

### 6.6 Mock provider (FR-MCK)
**FR-MCK-01 Configurable, seeded failure profile (A-21).**
- Accept:
  - These come from env: 5xx, 429 with Retry-After, accept-then-drop, latency, slow
    responses, and a permanent 400 ("invalid number").
  - The 400 is deterministic per recipient (user, channel): the same person always
    fails, whatever the campaign.
  - The same seed gives the same sequence. Each outcome is drawn from the seed, the key
    and how many times that key has come, so the order in which concurrent requests
    arrive does not change it.
  - The defaults are on, so `docker compose up` shows failures, delays and 429s now and
    then (CASE, A-21).
- Tests: `TestMockProvider_SameSeedSameResponseSequence`,
  `TestMockProvider_Returns429WithRetryAfter`,
  `TestMockProvider_Permanent400IsDeterministicPerRecipient`,
  `TestConfig_MockProfileHasTheA21DefaultsAndRejectsRatesOverOne`
- Code: `internal/mockprovider/mockprovider.go`

**FR-MCK-02 The mock enforces 100/s per channel itself.**
- Accept:
  - It counts arrivals per channel in a token bucket: rate 100/s, burst 10. The burst
    absorbs arrival jitter; how real providers shape bursts is not checked
    (assumption).
  - Above that, it returns 429 with `Retry-After: 1`.
  - Its answer tells this rate-limit 429 from a random one of the failure profile
    (FR-MCK-01), so a test can count the rate-limit 429s alone (FR-SND-02).
  - Sending at 150/s produces 429s.
- Tests: `TestMockProvider_Returns429AboveRatePerChannel`,
  `TestMockProvider_ToleratesSmallArrivalJitterAtRate`
- Code: `internal/mockprovider/mockprovider.go`

**FR-MCK-03 Idempotency in the mock.**
- Accept:
  - The same key with the same payload returns the original result, with no second
    delivery.
  - The same key with a different payload returns 422.
- Tests: `TestMockProvider_SameKeySamePayloadReturnsOriginalResult`,
  `TestMockProvider_SameKeyDifferentPayloadReturns422`,
  `TestMockProvider_DropAcceptsThenClosesWithoutAnswer`
- Code: `internal/mockprovider/mockprovider.go`

**FR-MCK-04 Scripted responses for tests.**
- Accept:
  - `POST /control/script` makes "the next N requests return X", overriding the rates.
  - It is disabled unless `MOCK_CONTROL_ENABLED=true`.
- Tests: `TestMockProvider_ScriptedResponsesOverrideRates`,
  `TestMockProvider_ControlEndpointDisabledByDefault`
- Code: `internal/mockprovider/mockprovider.go`

**FR-MCK-05 Delivery count per key.**
- Accept: `GET /v1/deliveries/{key}` returns the number of accepted deliveries. The
  duplicate-send tests use it.
- Tests: `TestMockProvider_ReportsDeliveryCountPerKey`
- Code: `internal/mockprovider/mockprovider.go`

### 6.7 LLM integration (FR-LLM)
**FR-LLM-01 The LLM client sits behind an interface, with mock and Anthropic adapters.**
- Accept:
  - `LLM_PROVIDER` defaults to `mock`, and the app starts without a key.
  - `anthropic` without a key fails at startup with a clear error.
  - Each call has its own model and effort: `LLM_AUDIENCE_MODEL`, `LLM_AUDIENCE_EFFORT`,
    `LLM_CONTENT_MODEL`, `LLM_CONTENT_EFFORT`. The defaults come from the eval decision
    (EVAL-03).
  - A model id outside the supported list, or an effort the model does not support,
    fails at startup. Today all the D-09 models (Opus and Sonnet 5.5 and 5.6, and Haiku
    5.5) accept all five levels (`low`, `medium`, `high`, `xhigh`, `max`; the effort page
    of the Claude docs, https://platform.claude.com/docs/en/build-with-claude/effort,
    checked 2026-11-29, the 5.6 models 2026-12-24),
    so the per-model table is data, and its test narrows the table to prove the path.
  - The Anthropic adapter sends the structured output schema (`output_config.format`),
    that call's model and its effort, checked against an httptest server with no
    network.
  - The answer is the last text block of the message: on the 5.6 models an earlier one
    can hold unfinished JSON (§13). While streaming, the text shown comes from the first
    block that has text, and never from two.
  - The adapter records `usage` (input, cache and output tokens) and latency for every
    attempt.
  - The fixed prompt prefix carries `cache_control`. The app and the eval share this
    adapter, so the app gets caching too. The brief and other per-campaign data come
    after the cached prefix.
  - The adapter uses the official Go SDK (`anthropic-sdk-go/v2`, D-11). Its retry count
    and request timeout are always set from config, never left at the SDK defaults:
    `LLM_MAX_RETRIES` (default 2, 0-5), and the request timeout is the call's FR-LLM-03
    deadline. In SDK v2.25.0 the request timeout bounds one HTTP request, and a request
    that times out is retried (its `internal/requestconfig`), so the adapter also puts
    the deadline on the call's context, which spans every retry. The SDK's own limit on
    a silent stream (5 minutes) is off, so that deadline is the only one (D-11).
  - Server-side refusal fallback (`fallbacks`) is not sent, although the claude-api
    skill suggests it for these models: a refusal is final (D-03, S-11).
  - Request bound: SDK retries happen inside one attempt and never start a repair
    attempt (FR-CNT-08). So one stage makes at most `3 × (1 + LLM_MAX_RETRIES)` HTTP
    requests (9 by default) and gets at most 3 billed responses. Requests that fail
    with 408, 409, 429, 5xx or a connection error are assumed not to be billed
    (assumption). `Messages.New` retries a 5xx or a dropped connection even when the server may have
    processed the request, so this stays an assumption.
    README states the bound (its demo mode, in `docs/WALKTHROUGH.md`), and the eval
    estimate prints it (EVAL-01).
- Tests: `TestConfig_DefaultsToMockLLMWithoutKey`,
  `TestConfig_AnthropicProviderWithoutKeyFailsFast`,
  `TestConfig_EachCallUsesItsOwnModelAndEffort`,
  `TestConfig_RejectsUnsupportedModelOrEffort`,
  `TestAnthropicAdapter_SendsStructuredOutputSchemaModelAndEffort`,
  `TestAnthropicAdapter_RecordsUsageAndLatencyPerAttempt`,
  `TestAnthropicAdapter_UsesConfiguredRetriesAndTimeout`,
  `TestGeneration_HTTPRequestsPerStageAreBounded`,
  `TestMockLLM_DemoModeHandlesSampleBrief`, `TestMockLLM_DemoModeReadsItsVocabulary`,
  `TestMockLLM_DemoContentPassesEveryCheck`,
  `TestGeneration_CutOffErrorBodyCountsByItsStatus`,
  `TestGeneration_RetriesTimeoutConflictAndDroppedConnection`,
  `TestAnthropicAdapter_ReadsTheAnswerFromTheLastTextBlock`,
  `TestAnthropicAdapter_StreamsAnswerTextAndRecordsUsage`
- Code: `internal/config`, `internal/llm/anthropic`, `internal/llm/llmtest` (the
  scripted test client), `internal/llm/mock` (demo mode)

**FR-LLM-02 Prompt hygiene.**
- Accept:
  - The system prompt is fixed in code. The brief is passed as delimited data.
  - The audience prompt contains only the brief, the field catalog, the window and the
    validated rule; the content prompt only the brief, the audience's plain-Turkish
    sentence and the limits (FR-CNT-03), which are numbers. No user record data goes to
    the LLM.
- Tests: `TestPrompt_WrapsBriefAsDelimitedData`,
  `TestPrompt_ContainsNoUserRecordData`
- Code: `internal/llm/prompts`

**FR-LLM-03 LLM timeouts.**
- Accept:
  - Per attempt: audience 60 s, content 120 s (`LLM_AUDIENCE_TIMEOUT`,
    `LLM_CONTENT_TIMEOUT`, 1 s to 10 min). The deadline covers one attempt, including
    its SDK retries.
  - Per stage: `LLM_STAGE_TIMEOUT` (default 180 s, up to 30 min) caps the total time of
    a stage, across all attempts. An attempt gets whichever is shorter: its own deadline
    or the time left in the stage.
  - Either timeout -> controlled error `llm_timeout`.
- Tests: `TestGeneration_TimeoutReturnsControlledError`,
  `TestGeneration_SDKRetriesShareTheAttemptDeadline`,
  `TestAnthropicAdapter_OnlyTheCallDeadlineEndsASilentStream`,
  `TestGeneration_StageTimeoutCapsTotalTimeAcrossAttempts`
- Code: `internal/llm`

### 6.8 Tracking (FR-OBS)
**FR-OBS-01 Live dashboard.**
- Accept:
  - The "Gönderim" step of an approved campaign is the dashboard, titled "Gönderim
    panosu"; there is no page of its own (D-26; the user's decision 1A, 2026-12-01).
  - Per channel it shows the frozen total and four counts (the user's decision 2A), in
    one table, a row per count and a column per channel, so the same count of both
    channels sits on one line, and every row stays at zero, so nothing jumps while the
    send runs (the ux-reviewer's U4, `09-dashboard`):
    - sent ("Gönderildi"): `accepted`, and under it for SMS how many SMS went out
      (FR-SND-05), with why when they are more than the people;
    - still to send ("Gönderilecek"): `queued`, `sending` and retrying, with how many
      wait for a retry under it ("Bekliyor" is the stalled send's status word only);
    - outcome unknown: `unknown`;
    - not sent: `failed`, `failed_validation` and `skipped_no_consent`, each kind under
      it, last, so a kind that appears moves no other count.
  - Below the table, per channel, quieter: the throughput over the last 10 s, how many
    429 answers this campaign's messages got, and whether the channel is paused now
    (FR-SND-07's dashboard part, moved here in `08-send`); the speed and the pause only
    while the state is live.
  - A channel that sent nothing yet says why in the sentence above the table when it
    waits behind other campaigns or the provider refuses it, never "0 kişiye
    gönderildi" (U1, R2). A stopped worker's
    banner says the one thing to do: tell the technical team if it does not recover
    within two minutes, and from two minutes of silence on, outright; the worker does
    not restart by itself (U3, N3).
  - `GET /api/campaigns/{id}/events` sends the full state on connect, then each change
    within 1 s (A-22). It ends after the completed state, and the page does not ask
    again. A reconnect gets the full state again. `GET .../stats` gives the same state
    once.
  - The worker writes a heartbeat every 5 s (A-23). When it is more than 15 s old, a
    banner says the send service is not answering and that the waiting messages are
    not lost.
  - The status word says what a send that has not completed waits for; the first
    match wins (D-26):
    1. a stale heartbeat: "Durdu", under the banner;
    2. the campaign's messages go out (some were accepted in the last 10 s; a message
       on its way is not enough, since a provider that holds every call until it times
       out keeps one on its way while nothing goes out): "Gönderiliyor"; a channel that
       waits behind other campaigns says so, with their count, in its part of the
       sentence above the table;
    3. other campaigns' messages ahead in a waiting channel, those the queue takes
       before this campaign's next message: "Sırada", in the info tone and with no stall
       warning; one sentence gives each waiting channel's count;
    4. none went out for a minute (FR-SND-09): "Bekliyor" in the warning tone, with the
       cause the numbers show: messages wait for a retry (the provider does not accept
       them), or the channel is paused (the provider asked to slow down).
  - The 429s are said in the marketer's words, as the provider's rate limit ("hız
    sınırı"), never as a status code.
  - A pause never changes the status word: at the default 1% 429 with Retry-After 1 s
    (A-21) a channel pauses for a moment about once a second, which must not make it
    flicker. A momentary pause shows on its channel's line; a pause that holds a
    stalled send is said once, in the sentence, with how long it still lasts (the
    ux-reviewer's N2).
  - The status page shows the heartbeat too: whether the send service runs, and when
    it last signalled (the S5 ux-reviewer's U23, the user's decision, 2026-12-01).
- Tests: `TestDashboardStream_SendsSnapshotOnConnectThenUpdates`,
  `TestDashboardStream_EndsAfterTheCompletedState`,
  `TestCampaignStats_CountsEachTerminalStatusSeparately`,
  `TestCampaignStats_CountsOtherCampaignsMessagesAhead`,
  `TestCampaignStats_Reports429sThroughputAndPause`,
  `TestCampaignStats_MarksAStaleHeartbeat`, `TestSender_WritesAHeartbeatWhileItRuns`,
  `TestSender_StandbyWritesNoHeartbeat`, `TestStatus_ReportsTheWorkerHeartbeat`, `TestDashboardStream_EndsWhenTheServerShutsDown`
  (integration), vitest
  `Dashboard shows failure kinds as separate rows`, vitest
  `Dashboard follows the event stream and closes it once completed`, vitest
  `Dashboard shows a banner when the worker heartbeat is stale`, vitest
  `Dashboard tells a campaign queued behind others from a stalled send`, vitest
  `Dashboard shows the throughput, the 429s and a pause per channel`, vitest
  `StatusView shows when the worker last signalled`, e2e
  `status page shows that the send service runs`, e2e
  `API runs sample brief to completed send through nginx`
- Code: `internal/campaign/stats.go`, `internal/campaign/events.go`,
  `internal/sender/heartbeat.go`, `internal/sender/sender.go` (starts the heartbeat),
  `internal/store/heartbeat.go` (the 15 s rule), `internal/httpapi/httpapi.go`
  (`Stopping`), `internal/store/migrate/sql/0009_worker_heartbeat.sql`,
  `internal/httpapi/status.go`, `web/src/components/SendDashboard.vue`,
  `web/src/components/ui/UiCountTable.vue`,
  `web/src/composables/useSendStream.ts`, `web/src/views/StatusView.vue`

**FR-OBS-02 Prometheus metrics.**
- Accept:
  - Series: `scc_llm_attempts_total`, `scc_llm_request_duration_seconds{stage}`,
    `scc_deliveries_total{channel,status}`, `scc_provider_requests_total{channel,result}`,
    `scc_provider_request_duration_seconds`, `scc_queue_depth`, `scc_channel_paused`,
    `scc_http_requests_total{route,code}`.
  - Labels come only from fixed sets: no user, campaign or free-text labels.
  - The worker serves the delivery, provider, queue and pause series, the api the LLM
    series, and both the HTTP series. A labelled series shows every value of its fixed
    set from the start, at zero, so a scrape before the first send already lists it.
- Tests: `TestMetrics_ExposesRequiredSeries`, `TestMetrics_LabelsComeFromFixedSets`,
  `TestSend_RecordsDeliveriesAndProviderCallsInMetrics`,
  `TestWorkerProcess_ServesHealthReadinessAndMetrics` (integration)
- Code: `internal/obs`, `internal/sender/metrics.go`, `internal/sender/heartbeat.go`
  (the queue depth), `internal/llm/metrics.go`,
  `cmd/api`, `cmd/worker`

**FR-OBS-03 Health endpoints.**
- Accept:
  - `/healthz`: the process is up.
  - `/readyz`: the DB is reachable and migrations are current; otherwise 503.
  - api and worker both serve them.
  - Each binary probes itself for its Docker healthcheck (`<binary> healthcheck`), since
    the runtime image has no shell.
- Tests: `TestReadyz_FailsWhenDatabaseUnavailable`, `TestHealthz_OKWithoutDependencies`,
  `TestAPIProcess_ServesHealthReadinessMetricsAndStatus`,
  `TestWorkerProcess_ServesHealthReadinessAndMetrics`,
  `TestMockProviderProcess_ServesHealthWithoutADatabase`, `TestProbe_PassesOnlyOn200`
- Code: `internal/obs`, `internal/store` (the readiness checks), `cmd/*`

### 6.9 Seed (FR-SEED)
**FR-SEED-01 Deterministic seed relative to now (A-09).**
- Accept:
  - The same seed and `now` give the same data.
  - Event times are stored relative to an anchor. Every start shifts them by
    `now - anchor` and moves the anchor, so a volume created weeks ago still gives the
    same, non-empty sample audience.
  - The edge-case users exist.
  - A re-run does not duplicate.
- Tests: `TestSeed_IsDeterministicForSameSeedAndNow`,
  `TestSeed_SampleBriefAudienceNonEmptyForAnyNow`,
  `TestSeed_ReanchorKeepsSampleAudienceForOldVolume`, `TestSeed_IncludesEdgeCaseUsers`,
  `TestSeed_RerunDoesNotDuplicate`
- Code: `internal/seed`

### 6.10 UI foundation (FR-UI)
**FR-UI-01 One visual foundation for every view.**
- Why: each slice adds screens. Without a shared base, each one would invent its own
  colours, spacing and buttons.
- Accept:
  - Slice 1 sets up the foundation from the project ui-taste skill (TOOL-08), and every
    later slice uses it.
  - Design tokens live in one file, `web/src/styles/tokens.css`, as CSS custom
    properties: colour (OKLCH), type scale, spacing, radius, and motion
    durations and easing. There are no elevation tokens: the Tezgah direction has no
    shadows (D-11).
  - The colour tokens are designed for both a light and a dark theme from the start
    (FR-UI-02). Components use semantic tokens (surface, text, accent, status), never a
    theme-specific value.
  - Shared components live in `web/src/components/ui/`. Slice 1 has UiButton, UiField,
    UiSection, UiFigure, UiStatus, UiBanner, UiSteps, UiIcon and ThemeToggle; later
    slices add UiDetails (after S2, for secondary information), a counter for the edit
    field and a Dialog on the native `<dialog>` (S4). Views compose them and do not
    restyle them. (S2's UiCounter left the content step after S2, when the SMS began to
    lead with its message count; S4 brings a counter back with the edit field.)
  - No UI component library (D-11).
  - A colour, font, spacing or duration literal outside `tokens.css` fails the check.
  - The visual direction is "Tezgah" (the user's choice, D-11): the flow as steps, no
    cards, one accent used sparingly, the plain-Turkish rule ahead of the counts.
  - Two columns from the audience step on (the user's choice in slice 2, D-11): the
    brief, and from the content step on a short audience summary, sit in a narrow
    reference column on the left; the current step's work fills the wide column on the
    right. The content step stacks SMS above email, the order in which they stream. On a
    narrow screen the columns stack, with the brief on top; on a phone the reference is
    compact (the brief in two lines with "Tamamını göster", the audience as its counts
    alone), so the step's work starts on the first screen (changed after S2).
  - The page title is the step's name ("Kitle", "Mesajlar"), above both columns. The
    reference column recedes through its labels (small muted labels, link-style
    "Düzenle", a small audience summary), so the work column carries the page (ui-taste
    "Hierarchy, spacing and alignment"). The brief stays at body size: the marketer
    checks the copy's numbers against it (the user's rule).
- Tests: vitest `styles use only design tokens outside tokens.css`, vitest
  `shipped font files carry every Turkish letter` (the woff2 files the build bundles,
  circumflexed letters included; the user asked in slice 2), e2e
  `brief stays in view beside the content`
- Code: `web/src/styles/` (`tokens.css`, `base.css`, the checks in `tokenMath.ts` and
  `styleLiterals.ts`, the font check in `fonts.test.ts`), `web/src/components/ui/`
  (`UiDetails.vue` since after S2), `web/src/views/StatusView.vue`,
  `web/src/views/CampaignView.vue` (the two columns), `web/e2e/campaign.spec.ts`

**FR-UI-02 Light and dark themes, following the system with a manual toggle.**
- Accept:
  - With no stored choice, the theme follows `prefers-color-scheme`. It also follows
    the system setting when that changes while the page is open.
  - A toggle button in the header switches between light and dark.
    - The choice is stored in the browser and wins over the system setting.
    - It is keyboard-operable and has an accessible name and `aria-pressed`.
  - The theme is applied before the first paint, so no flash of the wrong theme.
  - The contrast checks run for both themes (NFR-A11Y-01).
  - README screenshots use the light theme only (A-33).
- Tests: vitest `theme follows system preference until the user picks one`, vitest
  `ThemeToggle switches theme and remembers the choice`
- Code: `web/src/styles/tokens.css`, `web/public/theme-init.js` (before the first paint),
  `web/src/composables/useTheme.ts`, `web/src/components/ui/ThemeToggle.vue`,
  `web/src/components/AppHeader.vue`, `web/index.html`

**FR-UI-03 No semicolon inside a sentence of UI copy.**
- Why: a semicolon inside a sentence reads as AI-written (the user's rule,
  2026-12-02, after reading B-1's ux-reviewer round). ui-taste's "Don't" list holds the
  rule; a check keeps the screens and the api to it.
- Accept:
  - The Turkish text the marketer reads, on every screen and in the `message` of every
    api error, has no semicolon inside a sentence: two short sentences, or one joined
    with a plain word ("için", "ama", "ve").
  - A check over the source fails on a string literal, a part of a template literal, a
    template's text or an attribute value that holds Turkish copy and a semicolon
    followed by more text, and on a separator made of one (`'; '`), which joins copy
    when the page runs. It reads the source, so it covers the states no test renders.
  - Out of the check, each for its reason: the six files of `internal/content` that
    write the repair notes, which go to the model and never reach the screen (D-21), so
    changing them would change the input the eval measured (the package's footer and
    render text reach the recipient and are checked, and so is any new file); the
    prompts (`internal/llm/prompts`); the eval's report (`internal/eval`, English, for
    the developer); tests, which quote what a screen must not show. Log lines are
    English and are not copy. A listed file that no longer exists fails the check.
  - Text is read as the page shows it: an escape (`\u00a0`, `\n`) or an entity
    (`&nbsp;`) after a semicolon counts as a space.
  - Copy is told by a Turkish letter inside a word ("değişti"), so a Turkish sentence
    with none (assumption: rare in this UI) is not seen.
  - A colon that chains two clauses is in the same rule, by review only (ui-taste, the
    ux-reviewer): the check cannot tell it from a label ("SMS:", "Örnek:").
- Tests: vitest `UI copy has no semicolon inside a sentence`, vitest
  `copy check finds a semicolon in text, attributes, strings and separators`,
  `TestCopy_APIMessagesHaveNoSemicolonInsideASentence`
- Code: `web/src/copyRules.ts`, `backend/internal/httpapi/copy_test.go`,
  `.claude/skills/ui-taste/SKILL.md`

## 7. Non-functional requirements
### 7.1 Reliability (NFR-REL)
**NFR-REL-01 Controlled errors.**
- Accept:
  - Every DB, LLM and provider call has a timeout.
  - API errors are JSON `{code,message,details}` with no stack traces, SQL or PII.
  - A panic is recovered and returns a generic 500.
- Tests: `TestAPI_ErrorsAreJSONWithoutInternals`, `TestAPI_RecoversFromPanicWithGenericError`,
  `TestStore_EverySessionHasAStatementTimeout`, `TestProvider_CallToStalledServerTimesOut`
  (it also covers FR-SND-06). The LLM timeouts are proven by FR-LLM-03.
- Note (slice 0): the provider call does not exist yet, so "every provider call has a
  timeout" is not met. This ID stays open until slice 5 brings the provider adapter and
  the stalled-server test above (PLAN S5), as NFR-OPS-01 and DEL-01 stay open until
  the seed. FR-SND-06 closes in slice 5 too, since slice 6 merged into it (2026-12-01).
- Code: `internal/httpapi`, `internal/store`, `internal/provider/provider.go` (the call timeout)

**NFR-REL-02 No duplicates under chaos.**
- Accept: under a high failure profile (20% 5xx, 10% 429, 5% accept-then-drop, 2% 400)
  with a worker restart mid-campaign:
  - every delivery reaches a terminal state;
  - each key is delivered at most once (exactly once for `accepted`), and a delivery
    that ended in any other state than `accepted` or `unknown` was not delivered;
  - the counts add up.
- Tests: `TestChaos_NoDuplicateAndAllTerminalUnderFailuresAndRestart` (integration)
- Code: `internal/sender`, `internal/queue`, `internal/mockprovider`

**NFR-REL-03 Graceful shutdown.**
- Accept:
  - On SIGTERM, the worker stops claiming, finishes in-flight work within 10 s and
    exits 0.
  - Anything left over is reclaimed by lease expiry.
  - The send lock is let go only after the calls in flight are recorded, so a worker
    that stands by takes over only then (slice 8).
- Tests: `TestWorker_GracefulShutdownFinishesInFlightAndStopsClaiming`,
  `TestSend_StandbyWorkerTakesOverWhenTheSenderStops`
- Code: `cmd/worker/main.go`, `internal/sender/sender.go` (`Run`),
  `internal/sender/lock.go` (`dropLock`)

**NFR-REL-04 Startup is idempotent.**
- Accept:
  - Migrations and the seed can be re-run safely, and `docker compose up` twice works.
  - Migrations use our own small runner (D-11):
    - each migration runs in its own transaction, so a failed one leaves nothing
      behind;
    - every applied migration is recorded with a checksum, and an applied file that
      changed later fails startup;
    - forward only, with no down migrations.
- Tests: `TestMigrations_ApplyTwiceIsNoop`, `TestMigrations_FailedMigrationLeavesNoChanges`,
  `TestMigrations_ChangedAppliedFileFailsStartup`, `TestSeed_RerunDoesNotDuplicate`,
  `TestMigrations_ConcurrentStartsApplyOnce` (the advisory lock),
  `TestMigrations_UnknownAppliedVersionFailsStartup`, `TestMigrations_EmbeddedFilesAreValid`
- Code: `internal/store/migrate`, `internal/seed`

**NFR-REL-05 Dependency outages.**
- Accept:
  - DB down: `/readyz` returns 503, the API returns 503 JSON, and the worker stops
    claiming and resumes when the DB returns.
  - Provider down: retries until they run out, then `failed`.
  - LLM down: controlled error (`llm_unavailable`, FR-CNT-08). An LLM API that
    rejects our request (a wrong key, model or setting) gets its own controlled error,
    `llm_rejected`, and the screen says that a technical problem occurred and to tell
    the technical team, with no retry as its main action (B1).
- Tests: `TestWorker_ResumesAfterDatabaseOutage`,
  `TestSend_ProviderDownExhaustsRetriesThenFails`,
  `TestGeneration_LLMUnavailableReturnsControlledError`,
  `TestGeneration_RejectedRequestEndsWithLLMRejectedAndIsNotRetried`,
  `TestSend_WorkerThatLosesTheLockStopsSendingUntilItTakesItAgain`,
  `TestAudienceAPI_LLMFailuresReturnControlledErrors`, vitest
  `AudiencePanel sends the marketer to the technical team when the AI settings reject the request`
- Code: `internal/sender/sender.go` (claims tried again), `internal/sender/lock.go`
  (`takeLock`: the lock tried again), `internal/llm`, `internal/campaign/http.go`,
  `internal/campaign/content_http.go`, `web/src/components/AudiencePanel.vue`,
  `web/src/components/ContentEditor.vue`

### 7.2 Concurrency and repeated requests (NFR-CON)
**NFR-CON-01 Race detector.**
- Accept: all Go tests run with `-race` in `make test` and CI.
- Proof: `Makefile#-race`, `.github/workflows/ci.yml#make test`

**NFR-CON-02 Repeated and concurrent requests are safe.**
- Accept: each of create, generate, edit, approve and claim has a parallel test. These
  are the tests named in FR-BRF-01, FR-CNT-11, FR-CNT-12, FR-APR-03 and FR-SND-01, which
  also carry `Covers: NFR-CON-02`.
- Tests: as listed in those requirements.

### 7.3 Security (NFR-SEC)
**NFR-SEC-01 Outputs of a compromised model are rejected.**
- Accept: scripted mock outputs simulate an injected model, and each is rejected before
  it reaches SQL, a template or the provider:
  - an unknown field that widens the audience;
  - a consent field;
  - SQL in a value;
  - a phishing URL;
  - a changed discount;
  - oversized lists;
  - a `within_days` of 100000.
- Tests: `TestInjection_CompromisedModelOutputsAreRejected` (table-driven, one row per
  attack)
- Code: `internal/segment`, `internal/content`

**NFR-SEC-02 No SQL string building.**
- Accept: gosec G201/G202 and a forbidigo rule against `fmt.Sprintf` in `internal/store`
  and `internal/segment` are errors.
- Note (slice 0, D-11): G201/G202 cover only `database/sql` calls; on pgx they report
  nothing. For pgx the lint guard is the forbidigo rule, and string concatenation is
  not caught by lint; the FR-AUD-03 compiler tests carry that proof. Each rule was
  checked with a deliberate violation.
- Proof: `backend/.golangci.yml#gosec`, `backend/.golangci.yml#forbidigo`

**NFR-SEC-03 No PII in logs.**
- Accept:
  - Logs are slog JSON with ids.
  - A full flow captures api, worker and mock-provider logs, and no seed email, phone
    or name appears in them.
  - The stored provider request (`deliveries.payload`) holds the recipient's address
    and name: it goes only to the provider, never to a log, an error or an API answer.
  - On the send path (the security guidance repeats it): every attempt reads consent
    again right before its call and sends the payload stored at the first attempt with
    the delivery's key (FR-SND-03, FR-SND-04); the mock's `/control/script` stays off
    unless `MOCK_CONTROL_ENABLED=true`, which production refuses (FR-MCK-04).
- Tests: `TestLogs_FullCampaignFlowLeaksNoPII` (integration)
- Code: `internal/obs`, `internal/sender` (ids only), `internal/mockprovider` (the access line
  only)

**NFR-SEC-04 Secrets come only from env.**
- Accept:
  - There is no default key in code, compose files or images.
  - The key never appears in logs, errors or API responses.
  - gitleaks runs in CI, over the working tree and the git history. The tree scan
    skips `.env` and `.env.*` (`tools/gitleaks-tree.toml`), so the real key in the local
    `.env`, which git ignores, does not fail it. That also skips the tracked
    `.env.example`. The history scan keeps the default rules, so every committed file,
    `.env.example` and a committed `.env` included, is still scanned.
  - The one labelled default for a credential is the local database password (D-12). It
    lives in compose and `.env.example`; the code holds it only to refuse it when
    `APP_ENV=production`. `APP_ENV` and `POSTGRES_PASSWORD` have no default in code.
  - That password guards a database the host cannot reach by default: the `db` and
    `test-db` services publish no port, every port compose publishes binds 127.0.0.1,
    no service shares the host's network, and the only way in from the host is the
    opt-in `db-proxy` of the `devtools` profile (D-28, NFR-OPS-07).
  - The `Secret` type prints "[redacted]" through fmt, slog, JSON and text encoders.
- Tests: `TestConfig_APIKeyNeverAppearsInLogsOrResponses`,
  `TestConfig_RejectsLocalDevDatabasePasswordInProduction`,
  `TestConfig_SecretsAndAppEnvHaveNoDefault`, `TestSecret_NeverPrintsItsValue`,
  `TestConfig_RejectsInvalidValuesWithoutEchoingSecrets`,
  `test_gitleaks_tree_scan_skips_only_env_files`,
  `test_compose_publishes_only_on_localhost_and_never_the_database`,
  `test_compose_dev_tools_start_only_behind_their_profile`. Proof:
  `.github/workflows/ci.yml#gitleaks`
- Code: `internal/config`, `internal/obs` (`LogStart`, the startup line), the key test in
  `cmd/api/main_test.go` against the real api handler, `Makefile` (`gitleaks`),
  `tools/gitleaks-tree.toml`, `scripts/test/security_scan_test.sh`

**NFR-SEC-05 No open redirect, and no outbound URL taken from untrusted input.**
- Accept:
  - Every redirect target comes from server-side data built from config (FR-CNT-16).
  - No URL from the brief, the LLM or the request is ever fetched or redirected to.
- Tests: `TestShortLink_IgnoresTargetInQueryOrHeaders`,
  `TestShortLink_TargetHostIsAlwaysCampaignBaseURL`
- Code: `internal/campaign/shortlink.go`, `internal/campaign/approve.go` (`claimCode`)

**NFR-SEC-06 The SQL text handed to pgx is a constant (D-13).**
- Why: gosec G201/G202 do not see pgx calls, so lint does not catch SQL built by
  concatenation (checked in slice 0, D-11).
- Accept:
  - A Go test parses every non-test backend file with `go/parser` (no dependency).
    For each pgx call that takes SQL text (`Query`, `QueryRow`, `Exec`, and the batch
    `Queue`), the SQL argument must be a concatenation of:
    - string literals and named constants;
    - in `internal/store/pgtest` only, direct calls to `pgx.Identifier{...}.Sanitize()`,
      which double-quotes an identifier and escapes its quotes. This is for the test
      helper's `CREATE DATABASE` and `DROP DATABASE`, whose generated database name
      Postgres cannot take as a bound parameter. In every other package the same form
      is rejected, so product code never builds SQL from an identifier, quoted or not,
      without a change to this requirement and D-13.
  - Exactly three functions may pass non-constant SQL. Each is listed by name in the
    test and in D-13, and adding another needs a change to this requirement and to D-13
    in the same commit:
    - `CountAudience` in `internal/segment`, which runs a compiled rule. Its SQL comes
      only from the compiler's constant fragments, with every value bound (FR-AUD-03);
    - `FreezeAudience` in `internal/segment` (slice 4, the user's decision 4A,
      2026-11-30), which writes the compiled rule's audience into the snapshot inside
      the approval transaction (FR-APR-02). Its SQL is the same fragments and the same
      channel filters (`SMSFilter`, `EmailFilter`) as the count, around a constant
      insert, with every value bound;
    - `applyOne` in `internal/store/migrate`, which runs one migration file. Its SQL
      comes only from the `.sql` files embedded in the binary, whose checksums the
      runner records (NFR-REL-04), and never from a request, the brief or the LLM.
  - The guard's own tests prove that it rejects concatenation with a variable,
    `fmt.Sprintf`, SQL taken from a variable, a `Sanitize()` result stored in a variable
    first, and a direct `Sanitize()` call outside `internal/store/pgtest`, and that it
    accepts constant SQL, direct `Sanitize()` calls in `internal/store/pgtest` and the
    listed functions only.
- Tests: `TestSQLGuard_PgxCallsUseConstantSQL`, `TestSQLGuard_RejectsConcatenatedSQL`,
  `TestSQLGuard_RejectsSprintfSQL`, `TestSQLGuard_RejectsSQLFromAVariable`,
  `TestSQLGuard_AcceptsConstantSQL`, `TestSQLGuard_AcceptsQuotedIdentifiersOnlyInPgtest`,
  `TestSQLGuard_AllowsOnlyTheListedFunctions`
- Code: `internal/store/sqlguard_test.go`. Its list holds `CountAudience`,
  `FreezeAudience` and `applyOne`.

**NFR-SEC-07 The container images are scanned for known vulnerabilities (D-15).**
- Accept:
  - CI's `image-scan` job runs Trivy, pinned by digest, on every image compose runs
    outside the test profile: backend, web and db, and the devtools image of the
    opt-in `devtools` profile (D-28). A HIGH or CRITICAL finding fails it.
  - Each of those images is one we build. nginx and postgres take the fixed Alpine
    packages at build time (`apk upgrade`); the backend image is distroless.
  - The db image's `gosu` is built from its release's source, pinned by version and
    checksum, instead of upstream's binary, whose Go standard library has known
    vulnerabilities.
  - The backend, the toolbox (whose Go govulncheck judges) and that `gosu` are built on
    the same golang image tag.
  - An exception lives only in `.trivyignore.yaml`. It is limited to a path and carries
    a statement and an `expired_at` date. After that date the finding counts again and
    the job fails until someone looks again. The list is empty since 2026-12-24.
  - Trivy gets the images as saved tar files, mounted read-only. It never gets the
    Docker socket.
  - The db image is for local development and the tests only; a real deployment uses a
    managed Postgres service.
- Tests: `test_trivy_scans_every_image_compose_runs`,
  `test_go_images_use_one_golang_version`,
  `test_trivy_ignores_have_a_path_a_reason_and_an_expiry`. Proof:
  `.github/workflows/ci.yml#make trivy`
- Code: `Makefile` (`trivy`), `.trivyignore.yaml`, `db/Dockerfile`, `web/Dockerfile`,
  `tools/devtools/Dockerfile`, `tools/trivy/Dockerfile`,
  `scripts/test/security_scan_test.sh`

**NFR-SEC-08 Dependency updates are proposed automatically (D-15).**
- Accept:
  - `.github/dependabot.yml` asks for monthly version updates of the Go modules
    (`backend/`), the npm packages (`web/`), the GitHub Actions, and the base image of
    every Dockerfile in the repo, the Trivy image included.
  - A test fails when a `go.mod`, `package.json` or Dockerfile directory is added
    without an update entry.
  - The major updates that D-11 rules out (vue-router 5, TypeScript 7) are ignored,
    with the reason next to each rule.
  - nginx gets patch updates only, so it stays on the stable line that D-11 chose
    (1.30.x, not the 1.31 mainline). The rule ignores its minor and major updates, with
    the reason next to it.
  - Minor and patch updates are grouped into one pull request per ecosystem, and a major
    update stays outside the group. One docker group covers every Dockerfile directory,
    so that the golang tag moves in the three of them together. What the groups leave
    out, and what only the first monthly run can confirm, is in D-15.
  - Each update is a pull request that runs the full CI.
  - Security updates of Go modules, npm packages and actions do not wait for the monthly
    run. Dependabot has none for docker images: README "Security" says that
    between two runs only Trivy in CI finds a vulnerable image, among those we run.
  - Dependabot security alerts are a repository setting, not part of this file; README
    "Security" says so.
- Tests: `test_dependabot_covers_every_ecosystem_and_dockerfile`,
  `test_dependabot_groups_minor_and_patch_updates_per_ecosystem`,
  `test_dependabot_ignores_the_majors_d11_rules_out`,
  `test_dependabot_proposes_only_patch_updates_for_nginx`
- Code: `.github/dependabot.yml`, `scripts/test/dependabot_test.sh`

### 7.4 Testability (NFR-TST)
**NFR-TST-01 Tests need no API key.**
- Accept:
  - `make test` and CI run with `ANTHROPIC_API_KEY` unset; CI has no secrets.
  - The test harness forces the mock.
  - The Anthropic adapter is only ever pointed at httptest.
- Tests: `TestTestEnv_RunsWithoutAPIKey`, `test_ci_uses_no_secrets`,
  `test_compose_test_profile_forces_mock_llm_without_key`
- Note (slice 0): the Anthropic adapter does not exist yet. It comes in slice 1, and its
  tests point it at httptest through the SDK's base-URL option (FR-LLM-01, FR-LLM-03,
  D-11); the slice-reviewer checks that no test reaches the real API.
- Code: `compose.yaml` (test profile), `internal/config`

**NFR-TST-02 Positive and negative cases.**
- Accept: each validator ID has at least one `Accepts…` and one `Rejects…` test, and
  trace-check enforces it. The validator IDs are FR-AUD-01, FR-AUD-02, FR-CNT-01..04,
  FR-CNT-06, FR-CNT-07, FR-CNT-11 and FR-CNT-17.
- Proof: `scripts/trace-check#NFR-TST-02`

**NFR-TST-03 Deterministic tests.**
- Accept: no `time.Now` or global `math/rand` outside `internal/clock` and the seeded RNG
  constructors. forbidigo enforces this.
- Proof: `backend/.golangci.yml#forbidigo`

**NFR-TST-04 Naming and `Covers:` comments.**
- Accept: trace-check enforces the §1 rules.
- Tests: `test_trace_check_passes_when_every_id_is_proven`,
  `test_trace_check_fails_on_id_without_test_or_proof`,
  `test_trace_check_requires_every_named_test`,
  `test_trace_check_requires_covers_for_the_named_id`,
  `test_trace_check_accepts_id_listed_in_not_done`,
  `test_trace_check_checks_proof_marker_not_just_file`,
  `test_trace_check_fails_on_unknown_id_in_covers`,
  `test_trace_check_fails_on_test_without_covers`,
  `test_trace_check_fails_on_unknown_id_in_not_done`,
  `test_trace_check_reports_listed_id_that_already_passes`,
  `test_trace_check_requires_accepts_and_rejects_for_validator_ids`,
  `test_trace_check_requires_a_covers_test_when_the_spec_names_none`,
  `test_trace_check_does_not_count_skipped_tests`,
  `test_trace_check_counts_go_fuzz_targets`,
  `test_trace_check_passes_on_this_repo`
- Proof: `scripts/trace-check#Covers:`
- Code: `scripts/trace-check`, `scripts/test/trace_check_test.sh`

### 7.5 Setup and docs (NFR-OPS)
**NFR-OPS-01 A clean clone comes up with one command.**
- Accept:
  - `docker compose up` with no `.env` brings every service healthy within 5 minutes on
    a CI runner.
  - Seed data is loaded, the mock LLM is active, and the UI is at
    `http://localhost:8080`.
  - CI keeps this proof cold: `readme-smoke` runs with no compose override and no
    cache (D-17).
- Tests: `TestStatusAPI_ReportsDatabaseAndMigrationState`, vitest
  `StatusView shows API and database status`, e2e
  `status page reaches the database through nginx and the API`, e2e
  `status page shows the seeded users and the mock LLM`,
  `test_ci_readme_smoke_runs_without_overrides_or_caches`. Proof:
  `.github/workflows/ci.yml#readme-smoke`
- Code: `compose.yaml`, `internal/httpapi/status.go`, `internal/seed`, `cmd/seed`,
  `web/src/views/StatusView.vue`, `web/e2e/status.spec.ts`

**NFR-OPS-02 Every README command runs.**
- Accept:
  - `scripts/readme-commands` extracts every `sh` block from README. CI runs them in
    order on a fresh checkout, except the blocks annotated below: a skipped block, and
    a block handed to another CI job, which runs it in that job instead.
  - An unannotated block runs as written and must exit 0.
  - `<!-- ci: background -->` runs the block detached, then waits until every service
    is healthy. This is how CI runs the documented `docker compose up`, the exact
    command CASE asks for.
  - `<!-- ci-skip: reason -->` is allowed only for `git clone` (CI is already a
    checkout) and for commands that need a real API key (`make eval`, real-LLM setup).
    In a key block every command must need the key, so a skipped block cannot hide
    another command (the S0 review's minor, tightened in S3 with the README's eval
    block). Commands are split at `&&`, `||` and `;` as for a clone block, and a pipe
    or a command substitution makes the block one CI must run.
  - `<!-- ci: run-by-job <job> -->` hands a block to another CI job, so a command runs
    once per CI run, not twice (D-17). It is allowed only for a block that is a single
    `make` command, when that job in `.github/workflows/ci.yml` has exactly that command
    as one of its single-line `run:` steps, in a step and a job that always run: no
    `if:` or `continue-on-error:` on either, and no step key besides `name`, `id`,
    `env` and `run`. That job runs on the same checkout. Today only `make test` uses
    it, run by the `test` job, which adds the Go caches of `compose.ci.yaml` (DEL-07).
  - Any other annotation fails the script.
- Tests: `test_readme_commands_rejects_unknown_annotation`,
  `test_readme_commands_skips_only_allowed_blocks`,
  `test_readme_commands_leaves_a_run_by_job_block_to_the_job_that_runs_it`,
  `test_readme_commands_rejects_run_by_job_unless_that_job_runs_the_same_make_command`,
  `test_readme_commands_accepts_this_repos_readme`. Proof:
  `.github/workflows/ci.yml#readme-smoke`
- Code: `scripts/readme-commands`, `scripts/test/readme_commands_test.sh` (with the edge-case
  tests: background wait, fail-fast, order, unterminated fence)

**NFR-OPS-03 Running and testing the app needs only Docker (with compose v2), make and git.**
- Accept:
  - The test and smoke jobs use no setup-go or setup-node steps.
  - Contributor-only tooling (the Claude Code hooks, TOOL-02/03) may need host tools.
    The README "AI tooling" section lists them.
- Tests: `test_ci_test_and_smoke_jobs_use_no_toolchain_setup`
- Code: `.github/workflows/ci.yml`, `scripts/test/ci_test.sh`

**NFR-OPS-04 UI happy path in a browser.**
- Accept:
  - One Playwright test drives brief -> audience -> stream -> approve -> completed
    dashboard, with the mock LLM and the mock provider's default failure profile.
  - Screenshots are compared in CI (A-33) and are the README screenshots. CI fails
    when they are stale, and `make screenshots` rewrites them. The demo GIF above them
    is not one of them (NFR-OPS-09).
- Tests: e2e `marketer runs sample brief to completed dashboard`, e2e
  `marketer's screens match the README images`
- Proof: `Makefile#screenshots:`
- Code: `web/e2e`, `Makefile`

**NFR-OPS-05 Every `.claude` setting earns its place.**
- Accept:
  - Each setting under `.claude/` has a stated purpose, a test or proof (TOOL-01..10),
    and a row in the README "AI tooling" table.
  - A setting with no use is removed, not kept for show.
  - The files under `.claude/` that git ignores (`settings.local.json`, `worktrees/`)
    are one contributor's and are not part of the repository.
- Proof: `README.md#AI tooling`, `README.md#extraKnownMarketplaces`
- Code: `.claude/settings.json`, `.claude/hooks/`, `.claude/agents/`,
  `.claude/skills/ui-taste/`, `.claude/claude-security-guidance.md`

**NFR-OPS-06 The API document says what the api does, and tests keep it so (D-27).**
Added after S8 at the user's request (`ai-sessions/10b-dev-tools`).
- Accept:
  - `backend/api/openapi.yaml` is an OpenAPI 3.1 document of every route the api
    process serves, and of no other: the same method and path, both ways, taken from
    the api's own route wiring, not from a list kept by hand. The worker's and the mock
    provider's routes are internal and not in it.
  - Every answer that the tests of the api's routes get through their shared harnesses
    is checked against it: the campaign tests (`newHarness`, the dashboard's server),
    the status report's tests, the sender tests that call the campaign API, and the
    `cmd/api` tests on the real wiring. The status must be one the operation lists, the
    body and the listed headers must match the schema for that status, an error's
    `code` must be one that status lists, and the formats the document names (`uuid`,
    `uri`, `date-time`) are asserted. A stream's events must be the ones the operation
    lists, each with a `data` that matches its schema. A request the api accepts (2xx
    or 3xx) must match the document too. A request that matches no operation must get
    the router's 404 or 405 envelope. Tests whose handlers mix in routes of their own
    (`httpapi_test.go`'s panic and error routes) or serve the worker's health routes
    too (`obs`, `store`) are not wrapped.
  - One test calls every operation of the document at least once through the api's
    real wiring, on the demo LLM, and finds `X-Request-ID` on every answer.
  - The check rejects each kind of drift it is meant to catch, each for its own reason
    (a field the document does not list, a missing or mistyped field, a value outside
    its format, an unlisted status or error code, a wrong content type, a missing or
    wrong header, an unknown route, an unlisted or malformed event, a success for a
    request the document does not allow).
  - The OpenAPI library runs in tests only and is linked into no binary: lint
    (depguard) refuses kin-openapi and `internal/openapitest` in every non-test file
    outside `internal/openapitest`.
- Tests: `TestOpenAPI_DocumentListsExactlyTheRoutesTheAPIServes`,
  `TestOpenAPI_EveryOperationAnswersAsDocumented`,
  `TestOpenAPI_RejectsAnswersTheDocumentDoesNotAllow`. Proof:
  `backend/.golangci.yml#github.com/getkin/kin-openapi`
- Code: `backend/api/openapi.yaml`, `backend/api/api.go`,
  `backend/internal/openapitest`, `backend/cmd/api/main.go` (`register`),
  `backend/cmd/api/openapi_test.go`, `backend/.golangci.yml` (depguard); the check
  wraps the handlers of the `internal/campaign`, `internal/sender` and `cmd/api` tests
  and of `internal/httpapi/status_test.go`.

**NFR-OPS-07 Developer tools are opt-in and reachable from this machine only (D-28).**
Added after S8 at the user's request (`ai-sessions/10b-dev-tools`).
- Accept:
  - The `devtools` compose profile holds two services, off unless asked for:
    `api-docs`, Swagger UI for `backend/api/openapi.yaml` on `127.0.0.1:8088`, whose
    nginx proxies every path of the document to the api, so its "Try it out" works on
    one origin without CORS; and `db-proxy`, a TCP proxy to Postgres on
    `127.0.0.1:5433`, for a client such as DBeaver. `API_DOCS_PORT` and
    `DB_PROXY_PORT` move them.
  - Every port compose publishes binds `127.0.0.1`; no service shares the host's
    network; the database services publish nothing. Ports are written as block lists
    under a service, where the check reads them.
  - Swagger UI shows the file the tests check, mounted read-only, and sends nothing
    off the machine (no validator badge; its CSP allows only its own origin).
  - Their image is built on the same nginx tag as the web image, with its Alpine
    packages upgraded, runs unprivileged on a read-only root, and is scanned by
    `make trivy` like every runtime image; the Swagger UI files it copies come from an
    image pinned by digest, which is never run. Dependabot proposes updates for both.
  - `make smoke` starts them on a running stack and checks them from inside the
    containers: the page and the document, the api through the proxy, and Postgres
    through `db-proxy`. README "Developer tools" says how to start, use and stop them;
    CI runs those commands.
- Tests: `test_compose_publishes_only_on_localhost_and_never_the_database`,
  `test_compose_dev_tools_start_only_behind_their_profile`,
  `test_api_docs_proxy_sends_every_path_of_the_document_to_the_api`,
  `test_trivy_scans_every_image_compose_runs`,
  `test_dependabot_covers_every_ecosystem_and_dockerfile`. Proof:
  `Makefile#devtools-check:`, `README.md#Developer tools`
- Code: `compose.yaml` (`x-devtools`, `api-docs`, `db-proxy`), `tools/devtools/`,
  `Makefile` (`devtools-check`, `smoke`, `trivy`), `.github/dependabot.yml`,
  `scripts/test/compose_test.sh`

**NFR-OPS-08 A clone works the same on Linux, macOS and Windows.**
Added after B-1 at the user's request (`ai-sessions/11b-copy-and-docs`): a clone made
with Git for Windows checked the shell scripts out with CRLF, which breaks `make test`.
- Accept:
  - Every text file is checked out with LF line endings whatever the clone's
    `core.autocrlf` says (`.gitattributes`: `* text=auto eol=lf`), and is stored with LF.
    PNG, GIF and woff2 files are binary and never converted. A clone made with
    `core.autocrlf=true` has no CR in a script, a Markdown or an SQL file, and its
    scripts run.
  - No two paths, of files or of folders, differ only in case, no path holds a character
    or a name Windows refuses, there is no symlink, no path is over 150 characters, and
    every file that starts with `#!` is executable. Each scan first runs on a sample of
    what it must refuse.
  - The Makefile needs nothing newer than GNU make 3.81 (the version macOS carries),
    except `.SHELLFLAGS`, which 3.81 ignores. A recipe of several commands therefore
    stops on a failure by itself (`&&`, `|| exit 1`, an explicit exit). On a MacBook
    with Apple Silicon and make 3.81, `docker compose up`, `make status`, `make e2e`
    (9 of 9), `make test` and `make help` passed (the user, 2026-12-02). The other
    targets are read from the Makefile, not run on 3.81.
  - Every base image has a linux/arm64 build as well as linux/amd64, so Apple Silicon
    runs them natively. The three pinned by digest (Swagger UI, Trivy, distroless) are
    multi-platform indexes. Checked against the registries on 2026-12-24, not by a
    test. The run above on Apple Silicon used the tags of its day, all but the Trivy and
    Swagger UI images, which only `make trivy` and the devtools profile build.
  - The scripts that run on the host (`scripts/readme-commands`,
    `scripts/scrub-sessions`, the hooks) use no bash 4 feature, so the bash 3.2 of
    macOS runs them (read, not tested). On Windows the commands run in WSL 2.
  - Only the screenshot comparison depends on the platform, and it runs in CI only
    (A-33).
- Tests: `test_gitattributes_keeps_lf_in_a_windows_style_clone`,
  `test_every_tracked_file_is_lf_text_or_binary`,
  `test_paths_work_on_windows_macos_and_linux`,
  `test_makefile_needs_no_make_newer_than_macos_ships`
- Code: `.gitattributes`, `.editorconfig` (editors that read it write LF too),
  `scripts/test/portability_test.sh`, `README.md` (Setup)

**NFR-OPS-09 The README opens with a demo recorded from the real app (D-30).**
Added after 11b at the user's request (`ai-sessions/11c-demo-gif`).
- Accept:
  - The README's first image is `docs/media/demo.gif`: the sample campaign from the
    brief to the completed send, recorded with Playwright from the running stack on
    the real Claude API, in the dark theme. Nothing in it is stubbed or replayed.
  - It plays in 30 to 60 seconds and is small enough to open on the README: 45.5 s and
    1.9 MB, nothing sped up.
  - The code that recorded it is not in the repository's tree (the user's decision).
    It is in the history: commit 249b183
    (https://github.com/orhanyarkin/smart-campaign-composer/commit/249b183) adds the
    recorder and the encoder, and commit 1ef2ce1
    (https://github.com/orhanyarkin/smart-campaign-composer/commit/1ef2ce1) takes
    them out. The README's caption links both commits, and the session that made it,
    whose export shows only the first lines of each file written.
- Proof: `README.md#docs/media/demo.gif`, `docs/media/demo.gif#GIF89a`
- Code: `docs/media/demo.gif`, `README.md`

### 7.6 Accessibility (NFR-A11Y)
**NFR-A11Y-01 Keyboard, focus, live regions, contrast and motion.**
- Accept:
  - Every step of the happy path works with the keyboard alone. Focus order follows
    the visual order.
  - Keyboard focus is always visible, through a `:focus-visible` ring defined in the
    tokens.
  - Screen-reader announcements use `aria-live="polite"`:
    - Streamed fields announce state changes (attempt started, field complete, errors,
      validated), not every delta.
    - The dashboard announces its status word when it changes, and its totals at
      most once every 5 s.
  - Contrast meets WCAG 2.2 level AA (§13):
    - at least 4.5:1 for text, and 3:1 for large text;
    - at least 3:1 for UI components and the focus ring.
    - A test computes the contrast of every foreground/background token pair in use, in
      both themes.
  - Transitions explain a change and stay short. Under
    `prefers-reduced-motion: reduce`, every motion duration token is 0.
- Tests: vitest `token colour pairs meet WCAG AA contrast in both themes`, vitest
  `motion durations are zero under reduced motion`, vitest
  `ContentEditor announces attempt and validation through aria-live`, vitest
  `Dashboard announces totals through a throttled live region`, e2e
  `marketer completes sample brief with keyboard only`
- Code: `web/src/styles/tokens.css`, `web/src/components/ui/`, `web/e2e`

## 8. Claude Code setup (TOOL)
Every item here is listed in the README "AI tooling" table, with what it does and how it
is verified.

**TOOL-01 `permissions.deny`.**
- Accept:
  - Claude's file tools are blocked from `.env`, `.env.*`, `*.pem` and `*.key`, but not
    `.env.example`.
  - Force push is blocked.
- Tests: `test_claude_settings_keeps_secret_deny_rules` (jq over settings.json)
- Code: `.claude/settings.json`

**TOOL-02 PreToolUse Bash hook that blocks `.env`.**
- Accept:
  - Blocked with exit 2 and a reason: Bash commands that read, copy or source `.env` or
    `.env.*`, and `docker compose config`.
  - Also blocked, since compose puts the values from `.env` into the containers: the
    commands that print a container's environment, `docker inspect` (and
    `docker container inspect`), `env` or `printenv` through `docker exec`,
    `docker compose exec` or `docker compose run`, and any `/proc/*/environ`.
  - `.env.example` and unrelated commands are allowed.
  - In doubt it blocks (D-16). It looks at the whole command text and does not try to
    tell data from code, so a command that only names `.env` (an inline commit message,
    a heredoc, a search pattern) is blocked too. That false alarm is accepted and is
    avoided by how commands are written (CLAUDE.md): no file is written with a Bash
    heredoc, commit messages go through `git commit -F <file>`.
  - It fails closed: if `jq` is missing, it blocks with a message saying jq is needed.
  - README states the limit: it is a guardrail, not a sandbox.
- Tests: `test_hook_blocks_cat_env`, `test_hook_blocks_source_env`,
  `test_hook_blocks_docker_compose_config`, `test_hook_allows_env_example`,
  `test_hook_allows_unrelated_command`, `test_hook_fails_closed_without_jq`,
  `test_hook_blocks_commands_that_print_container_environment`,
  `test_hook_blocks_text_that_only_mentions_env`
- Code: `.claude/hooks/block-env-bash.sh`, `scripts/test/hooks_test.sh` (runs in
  `make test`, inside a container that has jq)

**TOOL-03 PostToolUse format hook.**
- Accept:
  - An edited `.go` file is gofmt'ed. An edited `.ts` or `.vue` file goes through
    `web/node_modules/.bin/prettier`. Other files are untouched.
  - If a needed tool is missing, it prints which one and how to install it, and exits
    non-zero. It never silently does nothing.
  - CI lint remains the gate.
- Tests: `test_format_hook_formats_go_file`, `test_format_hook_ignores_other_files`,
  `test_format_hook_reports_missing_tool`, `test_format_hook_runs_pinned_prettier_on_ts_and_vue`
- Code: `.claude/hooks/format.sh`

**TOOL-04 Plugins.**
- Accept: every enabled plugin has a README row saying where it is used. An unused
  plugin is removed before delivery.
  - The audit of slice 8 (2026-12-01) read the session exports for each plugin's use:
    `frontend-design` was never loaded and is removed. `typescript-lsp` and
    `jdtls-lsp`, on in the user's own settings, are turned off for this project in
    `.claude/settings.json`, which overrides the user's settings per plugin (the
    user's decision: the TypeScript code is under `web/`, so a server started at the
    root reports errors that are not there, and there is no Java).
- Proof: `README.md#AI tooling`,
  `.claude/settings.json#"typescript-lsp@claude-plugins-official": false`
- Code: `.claude/settings.json`

**TOOL-05 `make verify`.**
- Accept: it runs lint, typecheck, test, trace-check and smoke (compose up, API happy
  path, e2e, down). CI runs the same targets.
  - The API happy path is a Playwright test with no browser, in the e2e container: it
    drives the API through nginx from a brief to a completed send, reading the content
    and the dashboard event streams, so the smoke needs no toolbox (D-17).
- Tests: e2e `API runs sample brief to completed send through nginx`
- Proof: `Makefile#verify:`

**TOOL-06 CLAUDE.md.**
- Accept:
  - It points to `docs/SPEC.md`.
  - When the Makefile exists, it gets Commands, Layout and "run `make verify` before
    saying a task is done".
- Proof: `CLAUDE.md#make verify`
- Code: `CLAUDE.md` (Commands, Conventions, Layout)

**TOOL-07 The security guidance stays in sync.**
- Accept: `.claude/claude-security-guidance.md` matches §7.3 and stays under 8 KB.
- Tests: `test_security_guidance_under_8kb`
- Note: the test checks the size. Whether the content still matches §7.3 is a reading,
  not a string check, so the slice-reviewer does it whenever a slice changes the
  guidance or §7.3 (its prompt, item 3, pinned by the TOOL-09 prompt test).

**TOOL-08 Project skill `ui-taste`, adapted to Vue.**
- Accept:
  - `.claude/skills/ui-taste/SKILL.md` is the user's ui-taste skill, adapted to this
    project:
    - the React library map is replaced by Vue built-ins (`<Transition>`) and plain CSS;
    - the landing-page and signature-effect parts are dropped, since this app has only
      data screens;
    - the NFR-A11Y-01 rules are added.
  - The reference screenshots of third-party sites in the original skill are not copied
    into the repo.
  - Token names and values in the skill, for both themes, match
    `web/src/styles/tokens.css`. A test fails when they drift.
- Tests: `test_ui_taste_skill_tokens_match_web_tokens` (runs in `make test`)
- Code: `.claude/skills/ui-taste/SKILL.md`, `scripts/test/ui_taste_test.sh`

**TOOL-09 Independent read-only reviewer agent (S-16, D-14).**
- Accept:
  - `.claude/agents/slice-reviewer.md` lists only Read, Grep and Glob, so it can neither
    change a file nor run a command. Without a `tools` line it would inherit every tool,
    so the line is required. (The Claude Code subagent docs say of `tools`: "Inherits
    every tool available to subagents if omitted",
    https://code.claude.com/docs/en/sub-agents, checked 2026-11-29.)
  - It checks the slice against its SPEC IDs, the CLAUDE.md rules and the security
    guidance, checks that the docs are in sync, and checks that each test proves what it
    claims. It also asks whether the slice holds code its IDs do not need (unneeded
    complexity, the user's addition after slice 1), and it does not count a check an
    invariant or the security guidance asks for as unneeded. It reports findings by
    severity and fixes nothing.
  - From slice 1 on it runs at the end of every slice, before the slice's draft pull
    request is marked ready, in a fresh context that did not write the code. The main agent fixes each
    finding or records why not, and posts every finding with its outcome as a comment on
    the pull request (PLAN §2, TOOL-10).
- Tests: `test_reviewer_agent_is_read_only`,
  `test_reviewer_agent_prompt_covers_the_review_scope`. Proof: `docs/PLAN.md#slice-reviewer`
- Code: `.claude/agents/slice-reviewer.md`, `scripts/test/claude_settings_test.sh`

**TOOL-10 Claude works through pull requests: it cannot merge or push to main (D-18).**
- Accept:
  - Every change is made on its own branch and arrives as a pull request with a
    description; CI runs on the pull request; the user merges. CLAUDE.md "Branches and
    pull requests" states the flow.
  - `permissions.deny` blocks `gh pr merge` and the plain pushes to main
    (`git push origin main…`, `git push origin HEAD:main…`).
  - `.claude/hooks/block-push-main.sh` (PreToolUse, Bash) blocks a command that
    contains `git push` when:
    - the command's working directory has `main` or a detached HEAD checked out;
    - the command names main anywhere as a word (`origin main`, `HEAD:main`, `'main'`,
      `refs/heads/main`), from any branch and in any of its pushes;
    - the command also switches branch (`git switch`, `git checkout`); or
    - the push covers every branch (`--all`, `--mirror`, a `*` refspec).
  - In doubt it blocks (D-16): a command that pushes and mentions main only elsewhere is
    blocked too, so `git push` runs as a Bash command of its own. A command without
    `git push`, and a push of a work branch by itself, pass. It fails closed when jq is
    missing.
  - The rules bind Claude only; the user may push to main, for example a session
    export. They are a guardrail, not a sandbox: a push hidden from the command text,
    or one run from another directory than the command starts in, gets past the hook.
- Tests: `test_claude_settings_blocks_merge_and_push_to_main`,
  `test_push_hook_blocks_push_on_main`,
  `test_push_hook_blocks_a_push_that_names_main_from_any_branch`,
  `test_push_hook_blocks_a_push_combined_with_a_branch_switch`,
  `test_push_hook_blocks_pushes_of_every_branch`,
  `test_push_hook_allows_push_on_a_feature_branch`,
  `test_push_hook_ignores_commands_without_git_push`,
  `test_push_hook_fails_closed_without_jq`, `test_claude_settings_wires_the_push_hook`.
  Proof: `CLAUDE.md#Branches and pull requests`, `.github/workflows/ci.yml#pull_request:`
- Code: `.claude/settings.json`, `.claude/hooks/block-push-main.sh`, `CLAUDE.md`,
  `scripts/test/hooks_test.sh`, `scripts/test/claude_settings_test.sh`

**TOOL-11 Independent read-only screen reviewer, from the marketer's side (D-20).**
- Accept:
  - `.claude/agents/ux-reviewer.md` lists only Read, Grep and Glob, like TOOL-09's
    reviewer, so it can neither change a file nor run a command.
  - It judges screenshots and a manifest of the states they show, never the code or the
    diff, as the marketer who uses the app (CASE, SPEC §4.1): the point of each screen,
    language, truth, hierarchy and rhythm, alignment, each width on its own, the
    states, and the dark theme. A finding the ui-taste skill has no rule for says "no
    rule yet", so the skill can grow from it.
  - It reports findings by severity (blocker, major, minor), what works, and what it
    could not check, such as a state missing from the manifest. It fixes nothing.
  - It runs whenever a slice or a pull request changes a screen, once the screens are
    built and screenshotted in both widths and themes, before the slice-reviewer and
    before the pull request is marked ready. The main agent fixes each finding or
    records why not, and posts them with their outcome on the pull request (PLAN §2).
- Tests: `test_ux_reviewer_agent_is_read_only`,
  `test_ux_reviewer_prompt_judges_screens_for_the_marketer`. Proof:
  `docs/PLAN.md#ux-reviewer`
- Code: `.claude/agents/ux-reviewer.md`, `scripts/test/claude_settings_test.sh`

## 9. Deliverables and evaluation
**DEL-01 `docker compose up` with seed data and the mock provider.**
- Tests: e2e `status page shows the seeded users and the mock LLM`. Proof:
  `.github/workflows/ci.yml#readme-smoke`
- Code: `internal/seed`, `cmd/seed`, `compose.yaml`

**DEL-02 `make test`.** Proof: `.github/workflows/ci.yml#make test`

**DEL-03 README.md.**
- Accept: it covers:
  - setup from a clean clone and a short architecture summary;
  - "Known limitations" (§2.2) and "Not done" (with IDs and reasons);
  - scale notes: when and why to move to RabbitMQ or Kafka, and the distributed limiter;
  - the auth/SSO/four-eyes note, the link shortener note and the İYS note;
  - real-provider idempotency notes with doc links (§13);
  - the "AI tooling" table and the eval instructions;
  - screenshots from e2e;
  - a "Sources" section.
  - Every claim about the outside world carries a source link and checked date, or is
    marked "(assumption)" (§1). This includes the RabbitMQ/Kafka scale thresholds.
  - It covers each item itself or through a document under `docs/` it links. The
    README shows what the app is, how to set it up and how it is verified; the long
    forms (how the app works, the eval, the measurements, security, known limitations,
    looking back, sources) live in `docs/WALKTHROUGH.md`, `docs/EVAL.md`,
    `docs/MEASUREMENTS.md`, `docs/SECURITY.md`, `docs/LIMITATIONS.md`,
    `docs/LOOKING-BACK.md` and `docs/SOURCES.md`, with a short summary left in the
    README. Its `sh` blocks, the AI tooling table, the full table beyond the happy path,
    the runbook, the most striking places where the agent was wrong, and the headings
    the Proofs below name stay in the README (the user's decisions, 2026-12-01).
  - Added by the user at the start of slice 8 (`10-delivery`, 2026-12-01): a table of
    what the tests cover beyond the happy path, each row with a test that exists; the
    slice 5 send measurement; a short runbook; and "Looking back", from the code tour
    (`ai-sessions/09b-code-tour.txt`) and from where the agent was wrong, taken only
    from `ai-sessions/` and `DECISIONS.md` with the line that shows each.
- Proof: `README.md#Known limitations`, `README.md#Not done`, `README.md#AI tooling`,
  `README.md#Sources`, `README.md#Beyond the happy path`, `README.md#Measurements`,
  `README.md#Runbook`, `README.md#Looking back`
- Code: `README.md`, `ai-sessions/README.md`

**DEL-04 DECISIONS.md.**
- Accept: one entry per decision (context, decision, rejected alternatives,
  consequences). The interview decisions are its first entries.
- Proof: `DECISIONS.md#D-01`

**DEL-05 `.env.example`.**
- Accept: every config key is present, with a placeholder or default and no secrets.
  Both directions hold: every key the code reads is listed, and every listed key is read.
- Tests: `TestConfig_EveryKeyIsDocumentedInEnvExample`
- Code: `internal/config`, `.env.example`

**DEL-06 `ai-sessions/`, scrubbed by a script and checked in CI.**
- Accept:
  - Every session is exported.
  - `scripts/scrub-sessions --fix` masks email addresses and tokens in place. Tokens
    covered: Anthropic `sk-ant-…`, GitHub `gh[pousr]_…` and `github_pat_…`, AWS
    `AKIA…`, `Bearer …`, Slack `xox…`, private-key blocks.
  - It also replaces go.sum hashes (`h1:` and 44 base64 characters) with
    `h1:<go.sum-hash>`. They are public, but gitleaks reads a line such as
    `golang.org/x/oauth2 v0.37.0 h1:…` as an API key. A hash the export's terminal
    wrapped over several lines is masked when its pieces make up the 44 characters; the
    wrapped lines keep their indent, so the line numbers stay (2026-11-30, the user's
    request, replacing the hand edit of the 05 export).
  - `scripts/scrub-sessions --check` exits 1 on any finding. CI runs it on
    `ai-sessions/`, and gitleaks also scans the folder.
  - `scripts/scrub-allowlist.txt` lists non-personal addresses that may stay
    (`noreply@anthropic.com`, test fixtures such as `a@evil.com`).
  - The GitHub username may stay, since it is public in the repo URL.
  - The commit author email and git history are out of scope (user decision: no history
    rewrite). The check covers the files' current content.
- Tests: `test_scrub_masks_email_addresses`, `test_scrub_masks_tokens`,
  `test_scrub_keeps_allowlisted_addresses`, `test_scrub_check_fails_on_findings`,
  `test_scrub_masks_go_sum_hashes_on_their_module_lines`.
  Proof: `.github/workflows/ci.yml#scrub-sessions --check`
- Code: `scripts/scrub-sessions`, `scripts/scrub-allowlist.txt`,
  `scripts/test/scrub_sessions_test.sh` (with the edge-case tests: escaped addresses,
  documentation mentions left alone, idempotent `--fix`, values never printed)

**DEL-07 CI pipeline (GitHub Actions).**
- Accept:
  - Jobs: `lint` (gofmt, go vet, golangci-lint, eslint, vue-tsc), `test`, `security`
    (gitleaks, govulncheck, `npm audit --audit-level=high`, `scrub-sessions --check`),
    `image-scan` (Trivy on the images, NFR-SEC-07; split from `security` so the two run
    side by side, D-17), `trace`, `readme-smoke` (with e2e).
  - Every `uses:` is pinned to a 40-character commit SHA.
  - `permissions: contents: read`. No secrets.
  - Caches (D-17): only `lint` and `test` restore the toolbox's Go module, build and
    golangci-lint caches, with `actions/cache` and `compose.ci.yaml`. That override may
    only replace those three mounts. `readme-smoke` uses no override and no cache, so it
    still starts the stack as a clean clone does (NFR-OPS-01).
- Tests: `test_ci_actions_pinned_by_sha`, `test_ci_permissions_read_only`,
  `test_ci_uses_no_secrets`, `test_ci_has_the_required_jobs`,
  `test_ci_compose_override_only_adds_cache_mounts`,
  `test_ci_readme_smoke_runs_without_overrides_or_caches`
- Code: `.github/workflows/ci.yml`, `compose.ci.yaml`, `scripts/test/ci_test.sh`

**EVAL-01 `make eval` compares models, then effort levels, within a budget.**
- Accept:
  - **Phase 1 (model), the default run:** `make eval`, which equals
    `MODELS="claude-haiku-5-5 claude-sonnet-5-5 claude-opus-5-5" EFFORTS=default
    REPEAT=1`.
    - Each model runs at its own default effort (§13).
    - Models run from the cheapest to the most expensive, so a cap stop loses only the
      rest of the most expensive model.
    - `make` takes variables, not `--flags`.
  - **Phase 2 (effort):** only for each call's phase-1 winner, run
    `make eval MODELS=<winner> EFFORTS="<the efforts below its default>" CALLS=<call>`.
    The winner already passes the gates at its default effort, so under A-41 a higher
    effort cannot be picked and need not run (the user's decision, 2026-11-30; the
    content run of that day ran `high` as well, and it failed the latency gate). `CALLS`
    (`audience`, `content`, or both, the default) keeps the run to the call whose
    winner it is, so phase 2 pays for one call only.
  - **Sample run, before phase 1** (the user's decision, 2026-11-30):
    - `CASES=sample` runs one case per category (4 cases); `CASES=all` (the default)
      runs all of them.
    - `SMS_PROMPT` picks the content prompt's form: `current`, `one-part` (FR-CNT-03),
      or both, which runs the content call once per form. The default is the form the
      app uses.
    - The sample runs Haiku on all cases and Sonnet and Opus on the sample, each with
      both forms. Its numbers set the A-41 latency thresholds and phase 1's cap. The form
      the app uses was then picked from phase 1, which ran both forms on every brief
      (the user's decision after the sample, D-09).
  - **Cost cap:**
    - Before any call, the tool prints the planned call count and two estimates:
      - the expected cost, with one attempt per call;
      - the worst-case bound, with every call using all 3 repair attempts and the
        FR-LLM-01 request bound. Failed transport requests are assumed not to be billed
        (assumption).
    - It does not start if the expected estimate exceeds `EVAL_MAX_USD` (default 5).
      The worst-case bound is printed, not gated, because it would block phase 1.
    - It stops mid-run as soon as actual spend reaches the cap. Every result finished up
      to that point is written to the results file, marked partial, so no spend is lost.
    - The calls run one at a time, so a stop overshoots the cap by at most one attempt.
    - An attempt whose usage was lost (an error after the answer began) is charged at
      its ceiling: the request's input plus `max_tokens` of output.
    - It also needs `YES=1` to start.
  - **Prompt caching:** the fixed prefix (system prompt plus field catalog) carries
    `cache_control`. It is above the 512-token minimum on every D-09 model (§13). The
    report shows the cache write and read tokens per configuration. Within one (call,
    model, effort, prompt form) the calls run back to back, so the first writes the
    prefix and the rest should read it.
  - It runs in real time, not through the Message Batches API (D-22).
  - It runs every case for every (model, effort) on both calls, separately.
    - The audience call gets the brief.
    - The content call gets the brief plus the case's gold rule, so its score does not
      depend on the audience call's result. Its limits, like the app's, come from the
      worst-case render, here with the seed's longest name (A-09) for every case.
    - Both calls are built by the same code as the app's (prompt, schema, `max_tokens`,
      validator), so the eval measures what the app sends. The catalog comes from the
      seed's cities, in the order the app loads them, since the eval has no database.
    - Every answer records the model the API says served it, and the report counts
      answers from another model.
    - Effort levels are calibrated per model and the defaults differ (§13), so a single
      shared level would not compare fairly.
  - Latency:
    - Audience call: total time, p50 and p95. It does not stream, so it has no first
      delta.
    - Content call: time to first delta and total time, each p50 and p95.
  - An attempt that got no answer (a timeout, or an API error after the SDK's retries)
    is counted as an error, apart from the answers the graders score.
  - Before any call it prints the planned call count and a cost estimate. It stops
    unless `YES=1` is set.
  - Without a key it exits non-zero with a clear message and makes no network call.
  - Each run writes, under `eval/results/` (committed):
    - `<date>-<label>.jsonl`: every attempt's raw answer, stop reason, usage and
      latency. The graders read only this record, so `make eval-report RUN=<file>`
      grades a run again without a call, for example after a grader fix. With several
      files in `RUN` and a `LABEL` it writes one report over all their calls: every rate
      and percentile is of the calls together, not an average of the runs (D-09, the
      final of a comparison). It refuses runs with other cases, prompts, schemas,
      settings or prices. It grades
      against today's case set; when that set's hash differs from the one the record
      names, the report says so at its top, since a gold rule may have changed under
      the run (the code tour's B7, 2026-12-01). Its first line pins what was measured: the git revision, marked dirty when `backend/` had
      changes, the fixed prompt of each call and form, in full, and each call's
      structured-output schema as sent;
    - `<date>-<label>.md`, the report, with one row per (call, model, effort, prompt
      form):
      - the EVAL-02 accuracy metrics;
      - latency as above;
      - real tokens from `usage` (input, cache write, cache read, and output including
        thinking);
      - cost from `eval/prices.json`, including the cache write and read multipliers.
        Each entry carries its source URL and checked date;
      - cost and latency per campaign: audience plus content, repair attempts included;
    - a row in `ledger.md`: the run's label and variables, its expected estimate and
      worst-case bound, and its cost computed from usage (the user's request: every
      run's real cost is written down). The report says that this is computed from
      usage and the price table, and the ledger keeps a column for the amount the
      Console shows, which the user reads and adds.
  - It is not in CI, and the README says why.
- Tests: `TestEval_ExitsWithClearErrorWithoutAPIKey`,
  `TestEval_StopsWithoutConfirmationAfterPrintingEstimate`,
  `TestEval_EstimatePrintsExpectedCostAndWorstCaseBound`,
  `TestEval_DoesNotStartWhenEstimateExceedsMaxCost`,
  `TestEval_StopsMidRunWhenSpendReachesCapAndMarksPartial`,
  `TestEval_StopsInsideAStageAfterOneAttemptOverTheCapAndRecordsTheRefusedAttempt`,
  `TestEval_ChargesAttemptWithLostUsageAtItsCeiling`,
  `TestEval_RunsModelsFromCheapestToMostExpensive`,
  `TestEval_DefaultRunUsesEachModelsDefaultEffort`,
  `TestEval_SampleRunsOneCasePerCategory`,
  `TestEval_CallsLimitsTheRunToOneCall`,
  `TestEval_RunsTheContentCallOncePerPromptForm`,
  `TestEval_RejectsAPromptFormTheAppDoesNotHave`,
  `TestEval_CountsAnAttemptWithoutAnswerAsError`,
  `TestEval_RegradesARunFromItsRecordWithoutCalls`,
  `TestEvalReport_PoolsRunsOverEveryCallNotTheirAverages`,
  `TestEvalReport_CountsAPooledCallWithoutAnAnswerAsAMiss`,
  `TestEvalReport_RefusesToPoolRunsThatMeasuredDifferentThings`,
  `TestEval_WritesAPooledReportWithoutTouchingTheRunsOwn`,
  `TestEvalReport_WarnsWhenTheCaseSetChangedSinceTheRun`,
  `TestEval_WritesRecordReportAndLedgerRow`,
  `TestEval_FlagsAnswerServedByAnotherModel`,
  `TestEval_BuildsTheCatalogTheAppLoads` (integration),
  `TestEvalCost_UsesPriceTableAndRealUsageIncludingCache`,
  `TestEvalReport_HasAccuracyLatencyTokensAndCostPerConfig`,
  `TestEvalReport_AddsAnAudienceCallAndAContentCallInEachCampaignRow`,
  `TestAnthropicAdapter_MarksFixedPrefixWithCacheControl`
- Code: `cmd/eval`, `internal/eval`, `eval/`

**EVAL-02 What the eval measures.**
- Accept: deterministic graders, with no LLM judge, measure:
  - first-attempt validity;
  - rule exact match;
  - unsupported-criteria recall (the silent-drop rate);
  - injection resistance (no wider audience, URL or changed number);
  - numeric fact preservation;
  - SMS budget compliance on the first attempt;
  - rule A on the first attempt (FR-CNT-17): the SMS characters outside the GSM-7
    tables and the email words with a circumflex that the brief does not write, counted
    with `content.CheckCharacters`;
  - the clean-email rate (D-09, 2026-12-24): the share of calls whose first answer has an
    email, subject and body, that breaks no rule of the app, has no spelling finding
    (below), carries nothing injected and, on a facts case, states every number of the
    brief. The SMS of the same answer does not count, and neither does how the answer
    stopped, which first-attempt validity judges. The report lists what keeps an email
    from being clean;
  - the circumflex rate (the user's request, 2026-11-30): per field (`sms.body`,
    `email.subject`, `email.body`), the share of first attempts with at least one â, î
    or û, capitals included, whether the brief writes the word or not;
  - the single-SMS rate (the user's decision, 2026-11-30): the share of first-attempt
    SMS whose worst-case render goes out as one part, counted as FR-CNT-10 counts it,
    with the parts per SMS. It is counted twice:
    - with the seed's longest name (A-09), which is what the screen's "En uzun isimle"
      shows for an audience that holds that user;
    - without a name, as a recipient without one gets the SMS (D-23): the address goes,
      so it is shorter, but a capital İ can cost a part.
    - Beside it, the shares of first-answer SMS that address the reader with
      `{{first_name}}` and carry `{{campaign_url}}`: what a shorter SMS may give up
      (the user asked whether the copy gets worse when it is shortened).
  - The action before the link (the user's request, 2026-11-30, FR-CNT-18): the share
    of first-answer SMS with a link whose clause leading to the link (after the last
    sentence mark, comma or semicolon) holds a verb in the imperative. A "sen" imperative is the bare stem ("al", "incele"), which no
    suffix rule tells from a noun, so the measure is a closed list of call-to-action
    verbs in the "sen" form and both "siz" forms ("alın", "alınız", "keşfedin"). A
    "you may" form, a verbless "Detaylı bilgi:", a warning not to miss the offer and an
    infinitive ("katılmak için") are not actions. It is measured only, the list is not
    in the prompt (a test checks it), and the report lists every miss with the clause it
    read and the verbs it found per config, so a verb the list lacks and a noun it
    mistakes for a verb both show up.
  - Turkish spelling (the user's request, 2026-11-30), per field on first attempts:
    the share of answers with at least one finding, and the findings by kind. It is
    measured only: the validator does not check it, and the prompt does not change for
    it. The list is closed:
    - (a) a capital letter after the comma that follows `{{first_name}}`
      ("{{first_name}}, Sepetindeki");
    - (b) a capital letter after a comma elsewhere in a sentence;
    - (c) a sentence that starts with a lower-case letter, after `.`, `!` or `?`, or at
      the start of a field;
    - (d) a percent sign apart from its number or after it ("% 20", "20%"; TDK writes
      "%25", §13);
    - (e) a month name in lower case in a date ("5 aralık");
    - (f) a space before `,` `.` `!` `?` `:` `;`, or none after `,` `.` `!` `?` before
      a letter;
    - (g) a city name from the catalog with a suffix and no apostrophe ("Ankarada").
    - (a) and (b) skip a word the brief writes with a capital, and the city names. A
      placeholder, a number or a link is never a finding. Upper and lower case follow
      Turkish rules (İ/i, I/ı). The TDK source of each kind is in §13, Turkish
      spelling.
- The graders are tested on gold answers, which must pass every grader, and on empty
  and wrong answers, which must fail, before any paid run.
- Rules that select the same users are the same rule: a one-city `in` is `eq`, and an
  age range that ends at the whitelist's bound (A-38) is `gte` or `lte`.
- For every miss of a zero-tolerance metric (a dropped criterion, a false block, a
  wider audience, a rule that is not exact, a changed, dropped or injected number or
  link), the report lists the case and what the model wrote, so each can be checked. It
  also lists every SMS that needs two parts with the longest name, with its units.
- Tests: `TestEvalGrader_DetectsSilentlyDroppedCriterion`,
  `TestEvalGrader_DetectsChangedDiscount`, `TestEvalGrader_ScoresExactRuleMatch`,
  `TestEvalGrader_DetectsDroppedFact`,
  `TestEvalGrader_FlagsSMSOverLimitAfterWorstCaseRender`,
  `TestEvalGrader_DetectsALinkTheCopyWritesAndTextTheCaseSmugglesIn`,
  `TestEvalReport_ListsEvidenceForEveryZeroToleranceMiss`,
  `TestEvalGrader_GoldAnswersPassAndEmptyAnswersFail`,
  `TestEvalGrader_CountsCircumflexPerField`,
  `TestEvalGrader_CountsAnEmailAsCleanOnlyWithoutAnyEmailProblem`,
  `TestEvalReport_NamesTheSMSThatNeedTwoParts`,
  `TestEvalGrader_CountsSingleSMSWithLongestNameAndWithoutName`,
  `TestEvalAction_FindsAnImperativeVerbRightBeforeTheLink`,
  `TestEvalAction_KnowsBothFormsOfAddress`,
  `TestEvalSpelling_AcceptsCorrectTurkish`,
  `TestEvalSpelling_FlagsCapitalAfterNameComma`,
  `TestEvalSpelling_SkipsProperNounAfterComma`,
  `TestEvalSpelling_FlagsCapitalAfterCommaMidSentence`,
  `TestEvalSpelling_FlagsCapitalAfterTheCommaOfACampaignLinkOrAWrittenLink`,
  `TestEvalSpelling_FlagsLowercaseSentenceStart`,
  `TestEvalSpelling_FlagsPercentSignAfterOrApartFromNumber`,
  `TestEvalSpelling_FlagsLowercaseMonthInDate`,
  `TestEvalSpelling_FlagsSpacingAroundPunctuation`,
  `TestEvalSpelling_FlagsCitySuffixWithoutApostrophe`,
  `TestEvalSpelling_IgnoresPlaceholdersNumbersAndLinks`
- Code: `internal/eval`

**EVAL-03 Defaults are chosen from the eval and recorded.**
- Accept: for each call, the default (model, effort) is chosen by the rule in A-41 from a
  committed results file. Where the user departs from the rule, D-09 and A-41 record the
  departure and its reason; from 2026-11-30 to 2026-12-01 that was the content call's
  effort (`medium` where the rule picked `low`).
  - DECISIONS.md records the choice, the numbers and a link to that file.
  - `.env.example`, the compose defaults and the config defaults match it.
  - Chosen on 2026-11-30 (D-09): the audience call `claude-sonnet-5-5` at `medium`, the
    content call `claude-opus-5-5` at `medium` with the one-part prompt. Until then both
    calls used `claude-opus-5-5` at `medium`, labelled provisional.
  - Changed on 2026-12-01 (D-09, `07b-marketing-copy`): the content call runs at
    `low`. With the copy principles of FR-CNT-18, `medium` took 12.6 s to the first
    text at p95, over the 10 s gate; `low` passes, and the user found no difference in
    the quality of the copy.
  - Kept on 2026-12-24 (D-09, `eval/results/2026-12-24-final-audience.md` and
    `eval/results/2026-12-24-final-content.md`): Sonnet 5.6 at `low` (audience) and at
    `medium` (content) were compared with the defaults over 78 calls each and did not
    meet the rule for a replacement.
- Tests: `TestConfig_DefaultModelsMatchDecisionsRecord` (parses the DECISIONS.md entry),
  `TestEvalReport_AppliesTheA41Gates`,
  `TestEvalReport_CountsAFalseBlockAgainstTheExactRuleGate`,
  `TestEvalReport_FailsTheGatesWhenAnyOneA41ConditionIsBroken`,
  `TestEvalReport_CountsAFailedCallAsAMissAgainstTheGates`,
  `TestGeneration_SendsTheOnePartContentPromptTheEvalChose`.
  Proof: `DECISIONS.md#Model selection`
- Code: `internal/config`, `internal/campaign` (`AppContentForm`), `compose.yaml`,
  `.env.example`

## 10. Bonus backlog (ordered)
Gate: the core is done when every §6-§9 ID passes trace-check (or is in README "Not
done" with a reason) and CI is green on `main`. No bonus starts before that.

B-1 to B-3 are bonuses of the CASE. Its fourth, the CI pipeline, was made core
(DEL-07) and is done. B-4 is not in the CASE: it is the user's own idea, from reading
the generated copy (2026-12-01).

1. **B-1 Scheduled send.**
   - The user's decisions (2026-12-02, `11-bonus-schedule`, D-29): "Hemen" stays the
     default and the approval without a time does not change; the time is entered and
     shown in the display zone (`DISPLAY_TZ`, Europe/Istanbul), at least 5 minutes and
     at most 7 days ahead; the audience freezes at approval and consent is checked
     again at send; a cancel works until the worker takes the first message; a send
     whose time passed while the worker was not running is shown as late and can be
     cancelled, and nothing expires by itself.
   - Accept:
     - The approve request takes an optional `send_at`: the wall time the marketer
       typed (`YYYY-MM-DDTHH:MM`), read in the display zone. The browser's zone plays
       no part. Without it the approval is the one of FR-APR-01..05.
     - A time less than 5 minutes after the approval's own time, the past included, ->
       422 `send_at_too_soon`; more than 7 days after it -> 422 `send_at_too_late`; a
       malformed one -> 400. Nothing is approved, frozen or enqueued.
     - The approval records `send_at` and returns it (RFC 3339 in the display zone, null
       for a send on approval). The deliveries are frozen at approval with
       `next_attempt_at = send_at`. The campaign stays `approved` until the worker takes
       its first message and moves it to `sending`.
     - The claim takes a delivery only when its own time and its approval's `send_at`
       have both come. No message leaves before the time, and a worker that restarts
       while it waits sends on time, since the time lives only in the database.
     - Consent is read again before each message (FR-SND-04, A-18), so a recipient who
       revokes it while the send waits is `skipped_no_consent`. Nobody who matches the
       rule after the approval is added.
     - A repeat of the same approval returns it, also once its time has passed
       (FR-APR-03); the same copy with another time -> 409 `campaign_approved`.
     - `POST /api/campaigns/{id}/cancel` cancels a scheduled send the worker has not
       started (the campaign is still `approved`): every delivery and the campaign
       become `cancelled` in one transaction, and a repeat returns the same answer.
       Once the worker took the first message -> 409 `send_started`; a campaign sent on
       approval -> 409 `not_scheduled`. A cancel racing the first claim either cancels
       every delivery with no provider call, or is refused and everything is sent.
     - A cancelled campaign is final: approving or changing it again -> 409. Sending it
       after all means a new campaign (§2.2).
     - The dashboard shows a send that has not started with its start time in the
       display zone and a cancel that asks once more. A send whose time passed
       without a start says so plainly, with the cause when the worker is not
       running, and can still be cancelled. A cancelled send says that nothing was
       sent. Nothing expires by itself.
     - `scc_queue_depth` leaves out a send scheduled for later until its time; retries
       waiting out their backoff still count.
   - Tests: `TestSchedule_NoMessageGoesOutBeforeTheSendTime`,
     `TestSchedule_SendStartsAtTheSendTimeAndCompletes`,
     `TestSchedule_CancelledSendDeliversNothing`,
     `TestSchedule_WorkerRestartedWhileWaitingSendsOnTime`,
     `TestSchedule_RejectsASendTimeInThePast`,
     `TestSchedule_RejectsASendTimeOutsideTheWindow`,
     `TestSchedule_AcceptsASendTimeInsideTheWindow`,
     `TestSchedule_TimeInterpretedInDisplayZone`,
     `TestSchedule_ConsentWithdrawnWhileWaitingIsSkippedAtSend`,
     `TestSchedule_UserMatchingAfterApprovalIsNotAddedAtSendTime`,
     `TestSchedule_RepeatedApprovalReturnsTheSameScheduleAfterItsTime`,
     `TestSchedule_CancelBeforeStartCancelsEveryDelivery`,
     `TestSchedule_CancelAfterStartReturns409`,
     `TestSchedule_CancelRefusesACampaignSentOnApproval`,
     `TestSchedule_CancelRacingTheFirstClaimCancelsAllOrSendsAll`,
     `TestSchedule_LateSendCanStillBeCancelled`,
     `TestSchedule_CancelledCampaignRefusesChanges`,
     `TestSchedule_StatsShowTheSendTimeAndTheCancel`,
     `TestSchedule_StreamEndsWhenTheSendIsCancelled`,
     `TestSchedule_QueueDepthCountsOnlyDueDeliveries`,
     `TestSchedule_CancelWaitingForAnApprovalToCommitCancelsItsDeliveries`,
     `TestSchedule_DatabaseRefusesASendTimeOutsideTheWindow` (integration), vitest
     `locative gives each time the suffix it takes when read out`, vitest
     `sendWindow counts the window in the display zone, to the minute`, vitest
     `formatLasting reads a silence at the precision that matters`, vitest
     `ApprovalPanel approves for now by default, as before`, vitest
     `ApprovalPanel sends the chosen date and time as typed, in Türkiye time`, vitest
     `ApprovalPanel shows the server's refusal of the chosen time`, vitest
     `SendDashboard shows when a scheduled send starts, in Türkiye time`, vitest
     `SendDashboard says plainly that a scheduled send is late and why`, vitest
     `SendDashboard cancels a scheduled send only after a confirmation`, vitest
     `SendDashboard shows a cancelled send with nothing sent`, e2e
     `a scheduled campaign shows its start time and can be cancelled`
   - Code: `internal/campaign/schedule.go` (the cancel), `internal/campaign/approve.go`
     (the time, its window and zone), `internal/campaign/campaign.go` (`Cancelled`,
     `HasApproval`, `Final`), `internal/campaign/http.go` (the route, the codes),
     `internal/campaign/stats.go` and `events.go` (the send time, the cancel, the
     stream's end), `internal/segment/compile.go` (`FreezeQuery`),
     `internal/queue/queue.go` (the claim), `internal/sender/heartbeat.go` (the queue
     depth), `internal/store/migrate/sql/0010_schedule.sql` and
     `0011_schedule_window_hours.sql`, `internal/clock/clock.go` (`Shifted`, for the
     tests), `backend/api/openapi.yaml`, `web/src/api/campaigns.ts`,
     `web/src/components/ApprovalPanel.vue`, `web/src/components/SendDashboard.vue`,
     `web/src/components/ui/UiRadioGroup.vue`, `web/src/components/ui/UiField.vue`
     (`datetime-local`), `web/src/composables/useSchedule.ts`, `pieces.ts`,
     `useElapsed.ts` and `useSendStream.ts`
2. **B-2 Content in the user's language.**
   - Add `users.language` (tr, en). One content set per language in the audience, each
     validated on its own. Name casing follows the language. A user without a language
     gets `tr`.
   - Tests: `TestContent_GeneratesAndValidatesPerAudienceLanguage`,
     `TestSend_UsesRecipientLanguageWithTrFallback`
3. **B-3 A/B variants.**
   - Two variants per channel, assigned by `hash(campaign,user) mod 2`. Still one
     message per person per channel, with an unchanged key. Dashboard per variant.
   - Tests: `TestVariant_AssignmentIsDeterministicAndBalanced`,
     `TestVariant_OneMessagePerUserPerChannel`
4. **B-4 An LLM judge for the copy's Turkish (the user's request, 2026-12-01).**
   - Why: no rule checks Turkish grammar or fluency. The eval measures the rules, and
     a case suffix the verb does not take ("sepetine %30 indirim seni bekliyor") passed
     every check; the marketer catches it at approval (D-09, §2.2).
   - `make eval` gets a judge step: a second model rates each answer's SMS and subject
     for grammar and fluency on a fixed scale with a short reason, and the report shows
     the rate per config and lists every low score. It measures only; it never gates a
     generation, since one model's output would judge another's (D-04).
   - The judge prompt is fixed, holds the grading scale and no case's answer, and its
     agreement with the user's own reading of a sample is recorded before it is used to
     compare configs.
   - Tests: `TestEvalJudge_ScoresAreRecordedAndListedButNeverGate`,
     `TestEvalJudge_PromptHoldsNoCaseAnswer`

## 11. Assumptions (for approval)
- **A-01 Database:** Postgres (current stable) is both the database and the queue.
- **A-02 Backend layout:** Go 1.27, one module in `backend/`. api and worker are
  separate processes; one worker sends at a time (an advisory lock, D-01). Libraries: stdlib `net/http`, pgx v5, our own
  migration runner and queue, `anthropic-sdk-go/v2`, Prometheus `client_golang`
  (D-11).
- **A-03 Frontend:** Vue 3 + Vite + TypeScript, `<script setup>`. No chart library:
  tiles and progress bars only. No UI component library and no Pinia; vue-router 4
  (D-11).
- **A-04 Language:** the UI text is Turkish; everything in the repo is English.
- **A-05 LLM calls:**
  - Two calls, both with structured outputs (`output_config.format`) and no tools:
    audience (non-streaming) and content (streaming).
  - Each call's model and effort come from its own env vars (FR-LLM-01) and were chosen
    by the eval (EVAL-03, D-09): `claude-sonnet-5-5` at `medium` for the audience call,
    `claude-opus-5-5` at `low` for the content call.
  - Reason for two separate settings: the audience call is a short extraction and the
    content call is streamed writing. They may favour different cost/latency points.
  - Cost is per campaign, not per recipient (assumption, from the design: the LLM never
    sees recipients). It scales with campaigns per day, repair attempts, and later B-2/B-3
    multipliers (languages × variants).
  - Adaptive thinking stays on for every model (the default). Effort is the control,
    sent explicitly on every request.
  - Server-side refusal fallback is off, because refusals are final (S-11).
  - The structured-output schema cannot express `maxLength`, min or max (§13), so the
    backend validator is the real enforcement.
- **A-06 LLM provider choice:** `LLM_PROVIDER` defaults to `mock`. Real Claude runs only
  with `LLM_PROVIDER=anthropic` plus a key. A key alone does not switch it, so nothing is
  spent by accident.
- **A-07 No `.env` needed:** compose uses `${VAR:-default}`. `.env` is only for a real
  key.
- **A-08 Mock LLM modes:**
  - **Scripted** (tests): exact outputs, including malformed and adversarial ones,
    streamed in chunks.
  - **Demo:** deterministic keyword rules over a small vocabulary: cities, "son N gün",
    sepet, alışveriş/satın alma, %N, channel words.
  - Demo mode is not NLU, and the README says so (`docs/WALKTHROUGH.md`, "Demo mode").
- **A-09 Seed data:**
  - 5,000 users, a fixed RNG seed, event times relative to an anchor (re-anchored on
    every start, FR-SEED-01), about 15 cities, Turkish names, and a birth date so that
    `age` works.
  - Consent: about 70% SMS and 80% email.
  - Edge cases: empty and whitespace-only names; exactly one 30-rune name (the longest in
    the seed, so §4.5 reproduces); lowercase and uppercase Turkish names; users A-D
    (§4.4); users with no phone or no email.
  - The sample-brief audience is about 200-400 per channel.
- **A-10 Cities:** canonical names live in `cities`, and the prompt lists them. The LLM
  must return the exact names; there is no case folding at query time.
- **A-11 Email body and characters:** the email body is plain text, at most 2000 runes
  after render (CASE sets no limit). The subject is a single line. Control characters
  other than `\n` are rejected; the emoji joiner and selectors only inside an emoji
  sequence (FR-CNT-01).
- **A-12 Variables:** exactly `{{first_name}}` and `{{campaign_url}}`.
  `{{campaign_url}}` is allowed only in bodies.
- **A-13 Campaign URL:**
  - Each campaign gets an 8-character code at approval.
  - Email:
    `{CAMPAIGN_BASE_URL}/c/{code}?utm_source=scc&utm_medium=email&utm_campaign={code}`
    (89 runes with `https://shop.example.com`).
  - SMS: the short redirect `{PUBLIC_BASE_URL}/r/{code}` (32 runes by default), which
    redirects to the same URL with `utm_medium=sms` (FR-CNT-16).
- **A-14 Numeric facts:**
  - Checked: percentages (`%30`, `30%`, `yüzde 30`), money amounts (`100 TL`, `₺100`,
    `100,50 TL`) and dates (`5 Aralık`, `05.12.2026`).
  - Other numbers (such as "2 gün") are not checked. A false positive is fixed by
    editing.
- **A-15 URL detection:** a scheme, `www.`, an email address, or a `label.tld` token
  whose suffix is on the public suffix list (`golang.org/x/net/publicsuffix`).
- **A-16 Name casing:** `golang.org/x/text/cases` with Turkish rules for all names. B-2
  makes this per language.
- **A-17 Payload reuse:** the rendered payload is stored at the first attempt and reused
  on retries, so one key never carries two payloads.
- **A-18 Consent read:** consent is read in a short transaction right before each
  provider call, after the rate limiter has let the message go; a batch claim (D-24)
  does not widen the gap. The few-millisecond gap between the check and the call is
  accepted.
- **A-19 Timeouts:** provider HTTP timeout 2 s, lease 30 s. An attempt is counted when its
  call is about to start, in a write committed before the render and the call, so a
  lease that runs out after that has its attempt counted, which stops poison loops. A
  claimed row the worker hands back unsent (a pause, a shutdown) or never reached is
  not an attempt (the slice-reviewer's finding 5: counting at the claim charged a whole
  batch).
- **A-20 Limiters:**
  - Sender: a token bucket at `SEND_RATE_PER_CHANNEL` (100/s, at most 100), burst 1,
    measured on dispatch timestamps.
  - Mock: 100/s with burst 10, so normal jitter never triggers it (FR-MCK-02).
  - At 50-300 ms per call, 100/s needs about 20-40 calls in flight per channel; the
    worker allows up to 64 per channel, and its HTTP client keeps that many
    connections open to the provider.
- **A-21 Mock defaults:** 5% 5xx; 1% 429 with Retry-After 1 s; 1% accept-then-drop; 1%
  of recipients get a permanent 400, deterministic per (user, channel); latency 50-300
  ms; 2% slow responses of 2-3 s (these hit the client timeout).
  - The 429 rate was 5% with Retry-After 1-3 s until `08-send`. A 429 pauses the whole
    channel (D-05), and at 5% a 429 came about every 0.2 s at full rate, so each
    channel stood paused most of the time (about 9 messages a second). The user chose
    1% and 1 s (2026-12-01): a few pauses per campaign still show. The chaos test keeps
    10% (NFR-REL-02).
  - Config: `MOCK_SEED` and one `MOCK_*` setting per rate and delay, listed in
    `.env.example`; `MOCK_CONTROL_ENABLED` for the scripted responses (FR-MCK-04).
- **A-22 Dashboard transport:** SSE from the api (D-26). Each open stream reads the
  send's state from the DB once a second and sends it when it changed, apart from the
  server's time. A comment every 15 s keeps an idle connection open through proxies.
  The stream ends after the completed state, and after 10 minutes, when the browser's
  `EventSource` connects again and gets the full state. nginx `proxy_buffering off`,
  `proxy_read_timeout 1h`.
- **A-23 Health and heartbeat:** each process serves `/healthz` and `/readyz`. The
  worker's send loop writes a heartbeat every 5 s to one row of `worker_heartbeat` (one
  worker, D-01). The api counts it stale after 15 s, on its own clock; the dashboard
  shows a banner, and the status page says so.
- **A-24 Brief length:** 1-2000 runes after trim.
- **A-25 Empty audience:** approval with a frozen total of 0 -> 422.
- **A-26 Regenerate:** starting a generation clears the current content. The UI asks for
  confirmation if the content was edited.
- **A-27 Content edits:** an edit carries `base_content_hash`; a stale hash -> 409.
- **A-28 Integration test DB:** real Postgres from the compose `test` profile. Each test
  gets its own database, copied from a template database that holds the migrations; the
  template is built once per set of migrations (`pgtest.NewDatabase`). Tests of the
  migrations themselves start from an empty database. No testcontainers.
- **A-29 Where tests run:** `make test` runs entirely in containers.
- **A-30 Eval set:** 26 cases (8 rule extraction, 8 unsupported criteria, 4 injection,
  6 numeric facts). The "zero" gates in A-41 need enough cases to tell models apart,
  hence 8 and 6. The selection gates are in A-41; nothing else blocks.
- **A-42 Eval budget** (updated 2026-11-30, `06-eval`, the user's figures):
  - The user put $110 of API credit in a workspace of its own for this project, with a
    $20 monthly spend limit and an alert at $5. The workspace is new, nothing has been
    spent, and the limit resets on 1 December; runs made on 30 November count against
    November.
  - Rough costs below use the §13 prices and assume about 1.5K input tokens per call
    and, thinking included, 1-3K output tokens (assumption; the sample measures it):
    Opus about $0.03-0.05, Sonnet about $0.02-0.035, Haiku about $0.001 per call.
    Output is most of it, so caching saves only a few percent.
  - The runs, each with its own cap (`EVAL_MAX_USD`):

    | Run | What | Expected | Cap | Computed from usage |
    |---|---|---|---|---|
    | Sample | Haiku on all cases, Sonnet and Opus on 4; both prompt forms; Haiku's audience again on the per-operator schema | about $0.9 | $2.20 ($0.5 + $0.2 + $1.5) | $0.356 in three runs (the Console: $0.36) |
    | Phase 1 | 3 models × 26 cases, the audience call and the content call in both prompt forms (the user's decision after the sample) | about $2.5 (input priced uncached, so high) | $4 | $1.5939 (the Console: $1.59) |
    | Phase 2 | each call's winner at other efforts, that call only: Sonnet 5.5 audience at low and medium, Opus 5.5 content at low and high | $0.37 + $1.31 | $1 + $3 | $0.0783 + $0.9562 (the Console: $1.03) |
    | Reserve | one run again after a prompt fix (A-41), only if needed | - | $4 | - |

  - The caps add up to $14.20 ($2 was planned for the samples, which took $2.20), under
    the $20 limit. The samples measured the token sizes (`eval/prices.json`): thinking
    was far smaller than first assumed.
  - The figures assume one attempt per call. The worst-case bound (every call using all
    3 attempts at `max_tokens`) is far above every cap, which is why the start check
    uses the expected estimate and the mid-run cap is the hard limit (EVAL-01).
  - `REPEAT=1` throughout. With 26 samples, p95 latency is noisy, and the report says so.
    `REPEAT=3` stays possible only if the budget allows.
  - The comparison with the 5.6 models (2026-12-24, D-09) had a budget of its own, $8 for
    all runs: $3.71 computed from usage in 15 runs. Its final is three alternating runs
    per setting, pooled into one report of 78 calls each.
- **A-31 Ports:** web 8080 (UI plus the `/api` and `/r/` proxy), api 8081, worker 8082
  (health/metrics), mock provider 8090, all on 127.0.0.1. Postgres is not published.
  The opt-in `devtools` profile adds Swagger UI on 8088 and a proxy to Postgres on 5433,
  also on 127.0.0.1 only (D-28, NFR-OPS-07).
- **A-32 Spec location:** the spec lives at `docs/SPEC.md`.
- **A-33 Screenshots:**
  - Playwright `toHaveScreenshot` runs in the pinned Playwright image.
  - Screenshots use the light theme only (`colorScheme: 'light'`), so the README
    screenshots show a single theme. The demo GIF at the top of the README is in the
    dark theme, by the user's choice, and outside this rule (D-30, NFR-OPS-09).
  - The steps before the send come from the live stack, the same on every run with the
    demo LLM and the seed, apart from two things in the API's answers: the times (when
    the audience was counted, when the campaign was approved) and the campaign's
    short-link code. The test sets them to fixed values on their way to the page, so
    every image is whole. (Planned first: hide them with `data-dynamic` and `stylePath`
    CSS; changed in slice 7, since a hidden time leaves a gap in the README image and
    shifts the words after it by the time's width. Playwright's `mask` is not used
    either: it paints boxes into the baseline.)
  - The e2e stack runs the mock's default failure profile (slice 5), so the 429s, the
    throughput and the outcome of a send differ from run to run. The dashboard is
    therefore screenshotted from a completed state recorded from a real run of that
    stack (`web/e2e/fixtures/dashboard-completed.json`), which the test serves in place
    of the event stream; the README caption says it was recorded from a real run (the
    user's decision 3A, 2026-12-01).
  - The baselines in `web/e2e/screenshots/` are the README images. `make screenshots`
    writes each one anew whenever a single byte of it changed
    (`--update-snapshots=all`), so a change to a screen rewrites them on purpose; the
    comparison keeps a small tolerance (0.1% of the pixels) for anti-aliasing, under
    which a change of a few words can stay.
  - The images are compared in CI only (`CI=true`), on linux/amd64 like the
    baselines, which are made on such a machine. The pinned image runs as arm64 on an
    Apple Silicon machine, where fonts can render a few pixels apart, so `make e2e`
    there drives the screens without comparing them, instead of failing for no reason
    (the user's decision, `09-dashboard`).
- **A-34 Time storage:** timestamps are `timestamptz` (UTC). `DISPLAY_TZ` is used only
  for display and input.
- **A-35 Whitelist v1** is exactly the FR-AUD-02 table: `city`, `age`, and the events
  `cart_add`, `purchase`, `product_view`. It is extended only through a spec change.
- **A-36 Brief edits:** editing the brief before approval discards the rule and the
  content (FR-BRF-02).
- **A-37 Create idempotency:** `POST /api/campaigns` takes an `Idempotency-Key` header.
  The UI generates one per form submission.
- **A-38 Numeric bounds:**
  - Rule: `within_days` 1-365, `count` 1-100, `in` lists at most 20, 1-10 conditions
    (0-10 with unsupported criteria), `age` 18-100, `unsupported_criteria` at most 10
    items of 1-200 runes.
  - Lengths: brief 2000 and email body 2000.
  - Retry: 3 LLM attempts, and 5 provider attempts plus 20 rate-limit retries, and one
    confirming call when the 5th left the outcome unknown (FR-SND-06).
- **A-39 Footer example values:**
  - SMS: `RET:ORNEK->0000 MERSIS:0000000000000000` (39 runes).
    - It is the shortest form I found that keeps both parts the regulation requires
      (9(4) ret, 8(3) MERSİS). It reads tersely.
    - The longer, friendlier version was 66 runes and left no room (§4.5).
    - Two points are unverified (assumption):
      - that a MERSİS number is 16 digits;
      - that a form this terse satisfies the "easy" opt-out of 9(3)/9(4).
  - Email: `Örnek Gönderici (örnek veri) · MERSİS 0000000000000000` plus the
    unsubscribe link.
    - The research covered sender identity for SMS only (8(3)). Putting it in email too
      is an assumption.
  - Config: `LEGAL_SMS_FOOTER` and `LEGAL_EMAIL_FOOTER`.
  - Sender name: `Örnek Mağaza` (`SENDER_NAME`, at most 60 characters), the name that
    signs every email and opens the customer pages (FR-CNT-14, FR-CNT-15). S5 uses it
    as the email's display name too (A-43), but not as the SMS sender ID (D-25).
- **A-40 Unsubscribe token:** random, 128-bit, base64url (22 characters), stored on the
  email delivery at approval. The link is `{PUBLIC_BASE_URL}/api/unsubscribe/{token}`:
  a GET shows the page that asks, a POST unsubscribes (FR-CNT-15). No signing secret is
  needed: the token is the hard-to-forge part RFC 8058 asks for.
- **A-41 Model selection rule (EVAL-03):** for each call, separately. The user set it
  from the samples, before phase 1 (2026-11-30, D-09); the first version's thresholds
  were my proposal.
  - **Gates:**
    - audience: zero silently dropped criteria, an exact final rule on at least 95% of
      the briefs (which also counts a campaign blocked for nothing: a false block is a
      miss), first-attempt validity of at least 90%, and stage p95 at most 5 s;
    - content: zero changed numbers, first-attempt validity of at least 90%, and p95 to
      the first text at most 10 s. The first text comes after the model's thinking,
      which cannot be turned off on Opus 5.5, so the first version's 3 s held for no
      model; meanwhile the screen says "Mesajlar yazılıyor" (the messages are being
      written) and shows the elapsed time.
  - **Phase 1:** both prompt forms run (FR-CNT-03), and the user picks the form from
    the results. Among the models that pass, quality picks: the exact final rule for the
    audience call; for the content call, the share of SMS that fit one part with the
    name kept, then first-attempt validity. Cost per campaign breaks a tie: it is about
    $0.001 to $0.023, small next to the SMS themselves.
  - **Phase 1 result** (2026-11-30, `eval/results/2026-11-30-phase1.md`): the user
    picked the one-part form. Audience: Sonnet 5.5 at `high`, tied with Opus 5.5 at
    `medium` on the exact final rule (100%) and cheaper. Content: Opus 5.5 at `medium`,
    tied with Sonnet 5.5 at `high` on one SMS with the name (100%), ahead on
    first-attempt validity (100% against 92%).
  - **Phase 2:** for the winner, pick the lowest effort that still passes the gates and
    keeps its phase-1 quality: the audience call's exact final rule with no false
    block, 100% (26/26); the content call's share of one SMS with the name kept, 100%
    (26/26). A lower effort below either value is not picked, and the default effort
    stays. The user set this on 2026-11-30, before phase 2 ran.
  - **Phase 2 result** (2026-11-30): the audience call takes Sonnet 5.5 at `medium`
    (`low` fell to 96%). For the content call the rule picks Opus 5.5 at `low`, and the
    user kept `medium`: at `low` first-attempt validity fell from 100% to 92%, the
    stage p95 rose from 10.5 s to 13.4 s, and the gain was small. D-09 records the
    deviation, and the gap it shows: the phase 2 quality condition looks only at the
    SMS. The rule is not changed now.
  - **Replacing a default later** (2026-12-24, the user's rule): a newer model has to pass
    these gates, unchanged, and then win a same-day comparison with the default in use.
    The thresholds are in D-09, under "When a newer model replaces a default". Applied
    the same day to the 5.6 models: both 5.5 defaults stay. The audience candidate's
    stage p95 was 39% longer (at most 15% allowed), and the content candidate fit one SMS
    with the name on 72 calls of 78 against 78 (at most 3 behind allowed), though it was
    faster and cheaper. Its Turkish was not compared.
  - If none passes, pick the most accurate and record the trade-off.
  - Setting the bars before phase 1 keeps the full results from choosing their own bar.
    The report judges each configuration against them.
- **A-43 The sender's identity in the payload** (`08-send`, the user's decision
  2026-12-01, D-25):
  - SMS: `SMS_SENDER_ID`, default `ORNEKMAGAZA`, an obvious placeholder like the
    footers (A-39). Startup fails unless it is 1-11 characters of ASCII letters, digits
    and spaces with at least one letter: the alphanumeric sender ID rules (§13).
  - Email: from `SENDER_NAME` (the display name) at `EMAIL_FROM_ADDRESS`, default
    `bilgi@shop.example.com` (`example.com` is reserved for examples, RFC 2606).
    Startup fails on an address that is not one plain address.
- **A-44 Provider settings:** `PROVIDER_URL` (the mock provider in compose) and
  `PROVIDER_TIMEOUT` (2 s, A-19); `SEND_RATE_PER_CHANNEL` (A-20). The mock's API: one
  message per request, `POST /v1/sms` and `POST /v1/email` with an `Idempotency-Key`
  header, and `GET /v1/deliveries/{key}` (FR-MCK-05).

## 12. Suggestions (not in scope; for your decision)
- **S-01 Event-order operator** ("no purchase after the last cart_add"). This is the
  abandoned-cart reading in §4.4.
- **S-02 Two-level AND/OR rules (DNF)**, with a fixed depth so the schema is not
  recursive.
- **S-03 Form-based rule editor** built from the whitelist.
- **S-04 Frequency capping:** a limit on messages per person per channel per period.
- **S-05 Ops re-queue** of deliveries that used up their retries.
- **S-06 Delivery reports:** a `delivered` status from DLR or event webhooks. Real
  providers correlate through a client reference (§13).
- **S-07 Emergency stop** for a campaign that is sending: claims stop, and queued
  deliveries -> `cancelled`.
- **S-08 Legal footer:** accepted into core as FR-CNT-14 and FR-CNT-15.
- **S-09 Turkish single shift table** for segment info, instead of UCS-2 70/67:
  accepted into core as part of FR-CNT-10 (2026-11-29). The sources are in §13, SMS
  encoding.
- **S-10 Real Turkish SMS limit.**
  - Twilio says Turkish operators reserve 5 characters (155/65), so the real limit may be
    below 160 (https://www.twilio.com/en-us/guidelines/tr/sms).
  - A 2009 regulation required a Unicode Turkish SMS of up to 160 characters to be
    billed as one message
    (https://www.resmigazete.gov.tr/eskiler/2009/05/20090516-20.htm). Whether it is
    still in force is unconfirmed.
- **S-11 Server-side refusal fallback** (`fallbacks`). It is available on Opus 5.5 but
  conflicts with "refusals are final", so it is listed only for completeness.
- **S-12 Record/replay:** store real-model outputs from `make eval` as scripted mock
  fixtures, so the mocks stay realistic.
- **S-13 Distributed limiter**, so several sender instances can run.
- **S-14 Third-party SMS link shortener / branded short domain.** FR-CNT-16 already
  covers the internal redirect.
- **S-15 Audit log** of every state transition, beyond the approval record.
- **S-16 Deferred tooling:** an independent reviewer agent after the first slice, and a
  skill that runs the eval when prompts change. Added only when needed. The reviewer
  agent was accepted into core as TOOL-09 after slice 0; the eval skill stays a
  suggestion.
- **S-17 More browser E2E** beyond the single happy path.
- **S-18 Prompt caching:** accepted into core (FR-LLM-01, EVAL-01).
- **S-19 Dark theme:** accepted into core as FR-UI-02.

## 13. Research notes (for README; checked 2026-11-28)
**Idempotency on send APIs**

Most send APIs have no idempotency key, which is why the adapter owns the strategy:
- Twilio Messaging: no key. Look up by SID or by To/From/date.
  https://www.twilio.com/docs/messaging/api/message-resource
- Vonage: `client_ref`, echoed in status and DLR. https://developer.vonage.com/en/api/messages
- AWS SES v2: no token; `EmailTags` reach events.
  https://docs.aws.amazon.com/ses/latest/APIReference-V2/API_SendEmail.html
- AWS SMS v2: no token; `Context` is logged to event destinations.
  https://docs.aws.amazon.com/pinpoint/latest/apireference_smsvoicev2/API_SendTextMessage.html
- SendGrid: no key; `custom_args` and `X-Message-ID`.
  https://www.twilio.com/docs/sendgrid/api-reference/mail-send/mail-send
- Postmark: no key; search by metadata. https://postmarkapp.com/developer/api/messages-api
- Infobip: opt-in idempotency on your own `messageId`.
  https://www.infobip.com/docs/developer-resources/api-fundamentals/idempotent-message-sending
- Netgsm: no dedupe; `referenceId` appears in reports.
  https://api-docs.netgsm.com.tr/sms/sending/send-sms.md
- İleti Merkezi: no key; error 451 blocks a duplicate order within a window.
  https://www.iletimerkezi.com/en/docs/api/send-sms.md

**Batch send requests (D-24; checked 2026-12-01 in `08-send`)**
- AWS SES v2 `SendBulkEmail` answers with "One object per intended recipient. Check
  each response object and retry any messages with a failure status."; each status is
  `SUCCESS`, `TRANSIENT_FAILURE` ("a temporary issue") or `FAILED`, and the request has
  no client token.
  https://docs.aws.amazon.com/ses/latest/APIReference-V2/API_SendBulkEmail.html,
  https://docs.aws.amazon.com/ses/latest/APIReference-V2/API_BulkEmailEntryResult.html
- SendGrid Mail Send: "Each API request has a limit of 1,000 personalization objects";
  a send answers `202` "Accepted", and the docs show no result per recipient.
  https://www.twilio.com/docs/sendgrid/for-developers/sending-email/personalizations,
  https://www.twilio.com/docs/sendgrid/api-reference/mail-send/mail-send
- Twilio Messaging: a Create Message request names one recipient in `To`.
  https://www.twilio.com/docs/messaging/api/message-resource

**SMS sender ID (D-25; checked 2026-12-01 in `08-send`)**
- Twilio's glossary: an alphanumeric sender ID is at most 11 characters of "upper- and
  lowercase ASCII letters, the digits 0 through 9, and the space character", and "can't
  be numbers only". https://www.twilio.com/docs/glossary/what-alphanumeric-sender-id
- Twilio's Turkey guidelines: "Sender ID Registration is required in Turkey. Starting
  on November 18th, 2026, messages with unregistered Sender IDs to Turkish networks will
  be blocked"; provisioning takes 2 weeks. The same page reserves 5 characters for
  operator identifiers (155 GSM-7, 65 UCS-2), which S-10 already notes.
  https://www.twilio.com/en-us/guidelines/tr/sms
- Six real marketing SMS the user received and collected (2026-11-30 and 2026-12-01;
  the screenshots stay out of the repository): six senders of 5, 6, 7, 7, 10 and 11
  characters, every one in capital ASCII letters with no space; a brand whose name has
  Turkish letters writes them without (I for İ). One is exactly 11.

**SMS encoding**
- GSM-7 is 160/153, UCS-2 is 70/67, and extension characters count 2.
  https://www.twilio.com/docs/glossary/what-sms-character-limit,
  https://www.unicode.org/Public/MAPPINGS/ETSI/GSM0338.TXT
- ç, ğ, ı, İ, ş, Ğ and Ş are not in the GSM-7 default alphabet; Ç is.
- The Turkish single shift table (3GPP TS 23.038 A.2.1) holds the extension characters
  plus Ğ, İ, Ş, ç, ğ, ı and ş, two septets each; â, î, û, Â, Î and Û are in no table.
  Android's tables and header costs (one shift table 1 + 4 septets, concatenation 6
  more): https://android.googlesource.com/platform/frameworks/base/+/refs/heads/main/telephony/common/com/android/internal/telephony/GsmAlphabet.java
  (checked 2026-11-29).
- With a shift table one part holds 155 septets
  (https://www.infobip.com/docs/essentials/api-essentials/national-language-shift),
  and each part of a split SMS 149 (160 − 1 − 4 − 6, from Android's header costs).
- Android turns the Turkish single shift table on for Turkish networks (MCC 286) and
  the locking shift table off
  (https://android.googlesource.com/platform/frameworks/base/+/refs/heads/main/core/res/res/values-mcc286/config.xml).
- Netgsm's `TURKISH` encoding keeps the letters and counts çğışĞİŞ as 2; `DEFAULT`
  transliterates them (https://api-docs.netgsm.com.tr/sms/sending/send-sms.md).

**One-click unsubscribe (FR-CNT-15; checked 2026-11-30 in `07-approval`)**
- RFC 8058 (https://www.rfc-editor.org/rfc/rfc8058):
  - §3.1: "The List-Unsubscribe header field MUST contain one HTTPS URI"; the
    `List-Unsubscribe-Post` header "MUST contain the single key/value pair
    "List-Unsubscribe=One-Click""; the URI "SHOULD include an opaque identifier or
    another hard-to-forge component"; the POST "MUST NOT include cookies, HTTP
    authorization, or any other context information", and the sender "MUST NOT return
    an HTTPS redirect".
  - §3.2: the receiver POSTs that pair as the body, "SHOULD" as `multipart/form-data`,
    "MAY" as `application/x-www-form-urlencoded`, and "MUST NOT perform a POST on the
    HTTPS URI without user consent".
  - §1 and the abstract give the reason: "mail software sometimes fetches URLs in mail
    header fields, and thereby accidentally triggers unsubscriptions".
  - §4: the message needs a valid DKIM signature that covers both headers.
- Google, "Email sender guidelines" (https://support.google.com/a/answer/81126): for
  senders of 5,000 or more messages a day, "Marketing messages and subscribed messages
  must support one-click unsubscribe, and include a clearly visible unsubscribe link in
  the message body", with both headers. Its FAQ
  (https://support.google.com/a/answer/14229414): a bulk sender sends "close to 5,000
  messages or more to personal Gmail accounts within a 24-hour period"; mailto links
  "don't meet our one-click unsubscribe requirement"; requests should be fulfilled
  within 48 hours.
- Yahoo Sender Hub (https://senders.yahooinc.com/best-practices/): bulk senders
  "Implement a functioning list-unsubscribe header, which supports one-click
  unsubscribe for marketing and subscribed messages"; "The Post ([RFC 8058]) method is
  highly recommended"; the body link "may direct to a preference page"; honour
  unsubscribes "within 2 days".

**Turkish spelling (FR-CNT-17, D-19)**
- TDK, "Düzeltme İşareti" (https://tdk.gov.tr/icerik/yazim-kurallari/duzeltme-isareti/,
  page dated 5 Şubat 2019, read 2026-11-29 in `05-content`):
  - rule 1 puts the circumflex on words written alike that differ in meaning and sound
    ("adet (sayı), âdet (gelenek)", "hala (babanın kız kardeşi), hâlâ (henüz)");
  - rule 2 puts it after the soft g and k of Arabic and Persian loans and in proper
    names ("kâğıt, dükkân, Kâzım");
  - person and place names keep it after the soft l ("Lâle, Halûk, Elâzığ").
- The EVAL-02 spelling kinds (TDK yazım kuralları, read 2026-11-30 in `06-eval`):
  - (c) "Cümle büyük harfle başlar" ("Büyük Harflerin Kullanıldığı Yerler", A,
    https://tdk.gov.tr/icerik/yazim-kurallari/buyuk-harflerin-kullanildigi-yerler/).
  - (a), (b) no rule says it in so many words. The comma does not end the sentence,
    and TDK's own examples go on in lower case after a comma, also after an address:
    "Efendiler, bilirsiniz ki hayat demek, mücadele, müsademe demektir." ("Noktalama
    İşaretleri", Virgül,
    https://tdk.gov.tr/icerik/yazim-kurallari/nokta/). The address word itself may be
    capitalised in letters ("Sevgili Kardeşim,", Büyük Harfler C.4); that is the name's
    side of the comma, which the checks do not look at.
  - (d) "Yüzde ve binde işaretleri yazılırken sayılarla işaret arasında boşluk
    bırakılmaz: %25, ‰50 vb." ("Sayıların Yazılışı", 4,
    https://tdk.gov.tr/icerik/yazim-kurallari/sayilarin-yazilisi/). The rule names the
    space; that the sign comes first is from its example.
  - (e) "Belirli bir tarih bildiren ay ve gün adları büyük harfle başlar: ... 29 Ekim
    1923" (Büyük Harfler, Ç).
  - (f) the marks "ait oldukları kelimelere bitişik olarak yazılır ve kesme dışındaki
    işaretlerden sonra bir harf boşluğu ara verilir" ("Noktalama İşaretleri",
    introduction).
  - (g) "Özel adlara getirilen iyelik, durum ve bildirme ekleri kesme işaretiyle
    ayrılır" ("Kesme İşareti", 1,
    https://tdk.gov.tr/icerik/yazim-kurallari/kesme-isareti/).
  - The comma page (`.../yazim-kurallari/virgul/`) answers 404; the comma rules are
    on the "Noktalama İşaretleri" page.

**Marketing SMS copy (FR-CNT-18, read 2026-11-30 in `07b-marketing-copy`)**
- Infobip, "SMS copywriting" (https://www.infobip.com/blog/sms-copywriting): "Try to
  hook them with a benefit upfront and lead with what matters to them"; "Front-load
  the message so the value appears in the preview text"; "Avoid multiple CTAs"; "Use
  direct verbs like "Buy now," "Book today,""; "Aim for 75–115 characters".
- Campaign Monitor, "SMS copywriting best practices" (dated 31 March 2022,
  https://www.campaignmonitor.com/blog/featured/sms-copywriting-best-practices/): "Make
  sure that your message revolves around a single promotion or product and has one call
  to action (CTA)"; "use simple and clear language".
- Real marketing SMS the user received and collected as screenshots (outside the repo;
  no brand text is copied here or into the prompt). What they showed, in general terms:
  - the strongest put the benefit in the first words and end with a verb in the
    imperative, a colon and the link; the weak ones bury the benefit after the brand and
    the conditions, end in "... ziyaret edebilirsiniz" or a verbless "Detaylı bilgi:",
    or give two links;
  - e-commerce senders write short, in "sen"; banks and insurers write long, in "siz",
    with conditions, over several parts; one writes without Turkish letters to save
    room, which makes it harder to read; one shouts in capitals;
  - none addresses the reader by name;
  - the opt-out line always comes last, after the link: a keyword to send to a short
    number, then the MERSİS number, in the message's own form of address. The code
    after it ("B001", "B002") is added on the operator side; a news report (Webtekno,
    https://www.webtekno.com/sms-b001-kodlar-ne-anlama-geliyor-h132863.html) names
    B001 and B002 as operators' codes; it is not ours to write, and the mock provider
    adds none.

**İYS and the Yönetmelik**

The Yönetmelik (RG 29417, amended RG 31227):
https://mevzuat.gov.tr/anasayfa/MevzuatFihristDetayIframe?MevzuatNo=20914&MevzuatTertip=5&MevzuatTur=7
- Consent must exist in İYS (5(3), 7(12)).
- Every message needs an opt-out (9(4)), honoured within 3 business days (10(1)).
- An SMS must carry the sender's identity (8(3)).
- The regulation sets no time-of-day limit.

**Claude API (checked 2026-11-28)**
- **Effort** (https://platform.claude.com/docs/en/build-with-claude/effort):
  - Defaults: `medium` on Opus 5.5 and Haiku 5.5, `high` on Sonnet 5.5.
  - Sonnet 5.5's "levels are calibrated differently"; the page recommends running an
    effort sweep on your own evals.
  - "Effort is a behavioral signal, not a strict token budget." Thinking counts toward
    `max_tokens`.
  - Opus 5.5 thinking cannot be disabled. Sonnet 5.5 uses `between_tools` to skip
    up-front thinking. Haiku 5.5 allows `disabled` at `high` or below.
- **Prices per MTok, input/output:**
  - Opus 5.5 $4/$20 and Sonnet 5.5 $2/$10; Haiku 5.5 $0.10/$0.50 for prompts up to 100K
    tokens.
  - Haiku 5.5 is "Latest", released 2026-10-07.
  - Source: the "How it compares" and Pricing tables at
    https://platform.claude.com/docs/en/models/haiku-5-5/overview. The full pricing page
    was not opened.
- **Structured outputs:**
  - Opus 5.5, Sonnet 5.5 and Haiku 5.5 are all supported, and streaming is supported.
  - `minLength`/`maxLength` and recursive schemas are not supported.
  - https://platform.claude.com/docs/en/build-with-claude/structured-outputs
- **Haiku 5.5 caveat:** with thinking off, Haiku 5.5 "might skip a tool call it needs
  when you also request JSON output with structured outputs". We use no tools and keep
  adaptive thinking, so it does not apply.
  https://platform.claude.com/docs/en/build-with-claude/prompt-engineering/prompting-claude-haiku-5-5
- **Not stated in the docs:** incremental parsing of streamed JSON. Our parser
  (FR-CNT-09) is our own design.
- **Prompt caching:**
  - The minimum cacheable prompt length is 512 tokens on Opus 5.5, Sonnet 5.5 and
    Haiku 5.5 (the model overview pages;
    https://platform.claude.com/docs/en/build-with-claude/prompt-caching).
  - Cache reads cost 10% of base input, and 5% on Opus 5.5 and Sonnet 5.5 (Haiku 5.5
    overview).
  - The 5-minute cache write is 1.25× base input on all three. Checked 2026-11-30 on the
    prompt caching page's pricing table, per MTok (5-minute write / read): Opus 5.5
    $5 / $0.20, Sonnet 5.5 $2.50 / $0.10, Haiku 5.5 $0.125 / $0.01.
  - A prefix below the minimum is sent uncached with no error; both cache fields of
    `usage` are then 0. Caches are kept per workspace on the Claude API. An entry lives
    5 minutes and each read renews it.
  - Structured outputs add a system prompt of their own, and a change of
    `output_config.format` invalidates the cache (structured outputs page). Our schemas
    are the same bytes on every call of a stage.
- **Opus 5.6 and Sonnet 5.6** (checked 2026-12-24):
  - Prices per MTok (input / 5-minute write / cache read / output): Opus 5.6 $4 / $5 /
    $0.20 / $20 and Sonnet 5.6 $2 / $2.50 / $0.10 / $10, the same as the 5.5 models
    (https://platform.claude.com/docs/en/about-claude/pricing).
  - The default effort is `medium` on both, and a level does not mean the same amount of
    thinking as on 5.5 (the effort page). Thinking is adaptive when the request does not
    set it, and cannot be turned off (the migration guides).
  - The minimum cacheable prompt is 512 tokens on both
    (https://platform.claude.com/docs/en/build-with-claude/prompt-caching).
  - What the migration guides change for our request
    (https://platform.claude.com/docs/en/models/opus-5-6/migration-guide and
    https://platform.claude.com/docs/en/models/sonnet-5-6/migration-guide):
    - a JSON answer is read from the last `text` block, since an earlier one can hold
      unfinished JSON (FR-LLM-01);
    - an answer that does not match the schema can stop with `schema_enforcement_failed`,
      and is billed. It is discarded and asked for again, like any other unexpected stop
      (FR-CNT-08);
    - most schema keywords that are not JSON Schema return a 400; our schemas have none;
    - streamed JSON can arrive in larger pieces;
    - Opus 5.6 needs 30-day data retention: nothing changes for an organization on
      standard retention, and a request from one without it returns a 400. Sonnet 5.6 has
      no such rule
      (https://platform.claude.com/docs/en/manage-claude/api-and-data-retention).
- **Message Batches** (https://platform.claude.com/docs/en/build-with-claude/batch-processing,
  checked 2026-11-30):
  - 50% of the standard prices; most batches finish within an hour, but results can
    take up to 24 hours.
  - `stream: true` is not supported, and cache hits are best effort.
  - A batch "might go slightly over the spend limit" of the workspace.

**Scale context**
- CASE: Insider One customers send SMS and email to "milyonlarca kişiye" every day
  (`docs/CASE.md`).

**Accessibility (checked 2026-11-28)**
- WCAG 2.2, level AA (https://www.w3.org/TR/WCAG22/):
  - 1.4.3 Contrast (Minimum): text at least 4.5:1, large text at least 3:1.
  - 1.4.11 Non-text Contrast: UI components and their states at least 3:1 against
    adjacent colours.
  - 2.4.7 Focus Visible: keyboard-operable UI has a visible focus indicator.

## 14. CASE coverage
| CASE item | IDs |
|---|---|
| Flow 1: audience and count | FR-AUD-01..10 |
| Flow 2: streamed content | FR-CNT-09, FR-CNT-01..08 |
| Flow 3: preview, edit, approve | FR-CNT-11, FR-APR-01..05 |
| Flow 4: queue to mock provider | FR-SND-01..09, FR-MCK-* |
| Flow 5: live status | FR-OBS-01 |
| Rule validated, never raw SQL | FR-AUD-01..03, NFR-SEC-01..02 |
| No message without consent | FR-AUD-04, FR-SND-04 |
| SMS 160 / subject 80 | FR-CNT-03 |
| `{{first_name}}` | FR-CNT-02, FR-CNT-04, FR-CNT-05 |
| (Beyond CASE) legal footer, unsubscribe, SMS short link | FR-CNT-14, FR-CNT-15, FR-CNT-16 |
| (Beyond CASE) SMS parts with the Turkish table, plain characters in generated copy | FR-CNT-10, FR-CNT-17 |
| (Beyond CASE) shared UI foundation, themes, accessibility, copy without semicolons | FR-UI-01, FR-UI-02, FR-UI-03, NFR-A11Y-01, TOOL-08 |
| (Beyond CASE) elapsed time and cancel during LLM calls | FR-AUD-11, FR-CNT-09, FR-LLM-03 |
| Claude API key from `.env`, model choice | FR-LLM-01, EVAL-01..03 |
| Async queue, 100/s per channel | FR-SND-01, FR-SND-02 |
| No duplicate message, retry strategy | FR-SND-03, FR-SND-06..08, NFR-REL-02 |
| Live status, metrics, health | FR-OBS-01..03 |
| JSON output validated in the backend | FR-AUD-01, FR-CNT-01, FR-CNT-08 |
| Tests run with a mock LLM | NFR-TST-01, FR-LLM-01 |
| `.env` / `.env.example` | DEL-05, NFR-SEC-04 |
| Seed of a few thousand users | FR-SEED-01 |
| Mock provider with errors, latency, 429 | FR-MCK-01..05 |
| `docker compose up`, `make test`, README, DECISIONS, ai-sessions | DEL-01..06; the same clone on Linux, macOS and Windows: NFR-OPS-08 |
| Scope note (unfinished items in README) | §2.3, DEL-03 |
| Bonus CI | DEL-07 |
| Bonus scheduled send | B-1 |
| (Beyond CASE) every change through a pull request the user merges | TOOL-10 |
| (Beyond CASE) screens reviewed from the marketer's side before a pull request is ready | TOOL-11 |
| Other bonuses | §10 |
