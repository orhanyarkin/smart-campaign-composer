# Decisions

Each entry records one architectural decision: the context, the options considered, the
choice, why it was made, what it costs, and the spec IDs it shapes. Entries D-01..D-10
come from the spec interview (`ai-sessions/01-spec`, interview log rounds 1-9). D-11 and
the budget rules in D-09 come from the planning session (`ai-sessions/02-plan`). D-12 to
D-15 come from slice 0 (`ai-sessions/03-skeleton`), and its follow-up session
(`ai-sessions/03b-skeleton`) changed D-13, added to D-11 and D-15, and added D-16. D-17
and D-18 come from the work before slice 1 in `ai-sessions/04-audience`. D-19 comes from
slice 2 (`ai-sessions/05-content`, built in `05b-content`). D-20 and D-21 come from the
work after slice 2 in `ai-sessions/05c-marketer-ux`, which also changed D-11. D-22 and
the sample run and budget in D-09 come from slice 3 (`ai-sessions/06-eval`); D-09's
results and its acceptance come from `ai-sessions/06b-eval`. D-23 comes from the copy
work before slice 5 (`ai-sessions/07b-marketing-copy`), which also changed D-04, D-08
and D-19. D-24 and D-25 come from slice 5 (`ai-sessions/08-send`), which also changed
D-05. D-26 comes from slice 7 (`ai-sessions/09-dashboard`). Slice 8
(`ai-sessions/10-delivery`) changed D-01 (the send lock) and D-03 (`llm_rejected`), from
the code tour before it (`ai-sessions/09b-code-tour`). D-27 and D-28 come from the
developer tools after slice 8 (`ai-sessions/10b-dev-tools`), which also changed D-11,
D-12 and D-15. D-29 comes from bonus B-1 (`ai-sessions/11-bonus-schedule`), which also
changed D-07. D-30 comes from the README demo (`ai-sessions/11c-demo-gif`). The
dependency updates of 2026-12-24 (branch `dependency-updates`) changed D-11 and D-15. The
comparison with the 5.6 models the same day (branch `model-5-6-eval`) added to D-09. The
second round of updates after it (branch `dependency-updates-2`) changed D-11, D-15
and D-28.

- `docs/SPEC.md` holds the detailed requirements. Where an early interview answer and the
  spec differ, the spec is the later decision and wins.
- A decision changes only through an edit here, in the same change as the code and the
  spec.
- The session export keeps the interview answers but not every option text. An option
  marked *(reconstructed)* is the obvious alternative to the recorded answer, not a
  quote. An option marked *(not raised)* was not discussed in the interview.
- Facts about the outside world (API behaviour, prices, regulation, providers) are not
  repeated here. They are cited in `docs/SPEC.md` §13, checked 2026-11-28. The two
  exceptions are D-11 and D-30: their library versions, tools and maintenance facts
  name their sources in the entry.

| ID | Decision | Status |
|---|---|---|
| D-01 | Queue: a Postgres table, one sender process | accepted |
| D-02 | Segment rule: a flat, versioned AND list, compiled to bound SQL | accepted |
| D-03 | LLM output: strict backend validation, bounded repair, streamed but locked | accepted |
| D-04 | Copy rules: no links, no invented numbers, no suffixed names | accepted |
| D-05 | Duplicate sends: one idempotency key per recipient and channel | accepted |
| D-06 | Double approval: approve by content hash, once, in one transaction | accepted |
| D-07 | Audience frozen at approval: it may narrow, never widen | accepted |
| D-08 | SMS budget and legal footer | accepted |
| D-09 | Model selection | accepted |
| D-10 | Tests run in containers, on real Postgres and mocks | accepted |
| D-11 | Stack: few dependencies, exact versions | accepted |
| D-12 | Local database password: a labelled default, refused in production | accepted |
| D-13 | SQL handed to pgx is a constant, with three named exceptions | accepted |
| D-14 | An independent, read-only reviewer agent at the end of every slice | accepted |
| D-15 | Supply chain: image scans with expiring exceptions, and Dependabot | accepted |
| D-16 | The `.env` Bash hook stays simple: in doubt it blocks | accepted |
| D-17 | CI: each command runs once, Go caches in lint and test, Trivy in its own job, readme-smoke stays cold | accepted |
| D-18 | Every change goes through a pull request that the user merges | accepted |
| D-19 | Generated copy: GSM-7 characters in SMS, no circumflex in email (rule A) | accepted |
| D-20 | Screens are reviewed from the marketer's side, by an agent of their own | accepted |
| D-21 | Every content problem carries a code; the model and the marketer get their own text | accepted |
| D-22 | The eval runs in real time, not through the Message Batches API | accepted |
| D-23 | A recipient without a first name gets the copy without the form of address | accepted |
| D-24 | Claim from the queue in batches, send one message per provider request | accepted |
| D-25 | The SMS carries a sender ID of its own, not the sender's name | accepted |
| D-26 | The send step is the live dashboard, fed by one event stream per open page | accepted |
| D-27 | API document: OpenAPI 3.1 written by hand, held to the code by tests | accepted |
| D-28 | Developer tools: Swagger UI and a database port, opt-in, on 127.0.0.1 only | accepted |
| D-29 | Scheduled send: the time lives in the queue, the audience freezes at approval | accepted |
| D-30 | README demo: a Playwright recording of the real app, kept as a GIF only | accepted |

---

## D-01 Queue: a Postgres table, one sender process
- **Status:** accepted, 2026-11-28. Interview round 4. Changed 2026-12-01 in slice 8: the
  send lock keeps it to one sending worker (the code tour's B4).
- **Context:**
  - CASE asks for an asynchronous queue with at most 100 messages per second per
    channel, and leaves the technology open.
  - Approval freezes the audience and enqueues its deliveries. A crash between the two
    must not leave a frozen audience without queue jobs, or jobs without an approval.
- **Options considered:**
  1. RabbitMQ or Kafka as a separate broker. The snapshot lives in Postgres and the jobs
     in the broker, so an atomic approve needs a transactional outbox and a relay
     process.
  2. The `deliveries` table as the queue, claimed with `FOR UPDATE SKIP LOCKED` and a
     lease. **(chosen)**
  - For the rate limit:
    - a token bucket per channel inside the one sender process, shared by its
      goroutines; **(chosen)**
    - a distributed limiter shared by several sender instances (S-13).
- **Decision:**
  - Approval writes the snapshot rows and the queued deliveries in one transaction.
  - Workers claim with SKIP LOCKED and a 30 s lease. An expired lease is reclaimed and
    counts as an attempt.
  - A retry returns the row with `next_attempt_at`; the worker never sleeps on it.
  - The queue sits behind a small `Queue` interface.
  - One worker process runs the sender. Its per-channel token bucket enforces 100/s for
    all its goroutines.
  - Only one sender sends at a time (added 2026-12-01, the code tour's B4, the user's
    decision): the sender holds a Postgres advisory lock (`sender.LockKey`) on a
    connection of its own while it sends. A second worker on the same database stands
    by: it sends nothing, writes no heartbeat, and takes the lock when the first stops
    or loses it. The holder checks its lock connection every second; when the
    connection is gone, so is the lock, and it stops sending before it takes the lock
    again.
- **Why:**
  - Approve plus enqueue is atomic for free, inside one transaction. There is no extra
    service and no outbox relay in `docker compose up`.
  - The user has run RabbitMQ and Kafka at work and on their own project. At this
    scale they judged atomicity at approval to matter more than broker throughput.
  - The interface keeps a later move to a broker possible.
- **Cost:**
  - Postgres carries the queue traffic: polling, and one row update per attempt. One
    database caps the throughput.
  - The limiter holds only while there is one sender process. Before 2026-12-01 nothing
    enforced that: compose publishes the worker's port, so `--scale worker=2` fails on
    it, but a worker started another way (`docker compose run`, a second host) would
    have doubled the rate. The send lock now keeps it to one sender, so a second
    worker adds a standby, not throughput; scaling out still needs a distributed
    limiter (S-13). Until the holder notices a lost lock connection, two workers may
    send for up to about a second; leases and idempotency keys still keep a message
    from going twice.
  - When the holder's host or its network goes away without closing the connection,
    Postgres keeps the session, and so the lock, until TCP notices the peer is gone;
    with the operating system's default keepalive that can take far longer than a
    minute, and no worker sends meanwhile. The app sets no keepalive of its own
    (assumption: OS defaults; slice 8, the slice-reviewer's m3).
  - README must say when and why to move to RabbitMQ or Kafka (`docs/LIMITATIONS.md`,
    linked from its Known limitations). Each threshold needs a source or is marked
    "(assumption)" (DEL-03).
- **Spec:** FR-SND-01, FR-SND-02, FR-APR-02, NFR-REL-03, DEL-03, A-01, A-02, A-19, A-20,
  S-13.

## D-02 Segment rule: a flat, versioned AND list, compiled to bound SQL
- **Status:** accepted, 2026-11-28. Interview rounds 1, 2 and 6.
- **Context:**
  - Claude turns the brief into an audience rule. CASE says the rule is validated in the
    backend and LLM output never runs as SQL.
  - The brief and every LLM response are attacker-controlled
    (`.claude/claude-security-guidance.md`).
  - Structured outputs cannot express a recursive schema (§13), so the API cannot
    enforce a tree of any depth.
- **Options considered:**
  1. The model writes SQL or a WHERE fragment. Ruled out by CASE.
  2. A recursive AND/OR tree. The API cannot enforce it, and it is harder to validate and
     to describe in plain Turkish.
  3. Two-level AND/OR (DNF) with a fixed depth. Deferred (S-02).
  4. A flat AND list of conditions, where `in` gives OR inside one field. **(chosen)**
  - Sub-decisions:
    - Consent: part of the model's rule, or added by code to every query. **Code.**
    - A criterion the whitelist cannot express: drop it and continue (the audience is
      then wider than the brief asked), or block the flow and list it. **Block.**
    - "Did not purchase": the literal reading (no purchase in the window), or the
      abandoned-cart reading (no purchase after the last cart add). **Literal**; the
      other becomes S-01. §4.4 has the worked example.
    - "Last 30 days": calendar days, or a rolling N×24h window. **Rolling**, on an
      injected clock. The display zone comes from config.
    - Hand editing of the rule: no. The rule is only regenerated from the brief; a form
      editor is S-03.
- **Decision:**
  - The rule carries a `version`, its conditions, `requested_channels` and
    `unsupported_criteria`. It is decoded strictly: unknown fields, unknown enums and
    wrong types are rejected, never coerced. Keys are matched exactly, since
    `encoding/json` alone would accept `Field` for `field`.
  - Enum values, city names included, are matched exactly too (the user's decision,
    2026-11-29). The structured outputs page says the capitalization of `enum` values
    is not guaranteed, "typically in the first letter of a word following a space", and
    suggests comparing them without regard to case
    (https://platform.claude.com/docs/en/build-with-claude/structured-outputs, checked
    2026-11-29). Our enum values have no spaces, and a case-insensitive match of
    Turkish city names would need Turkish case rules (`i`/`İ`, `ı`/`I`) and could open
    new mistakes. A capitalization slip costs one repair attempt, and the eval counts
    such repairs.
  - Each condition has `field` and `op` and names its parameters, so every value has one
    JSON type (slice 1, `internal/segment/rule.go`): `value` for `city eq`, `values` for
    `city in`, `min` and `max` for `age` (`gte` takes `min`, `lte` takes `max`,
    `between` both), and `count` and `within_days` for the events (`none` takes only
    `within_days`). A parameter the pair does not take must be absent, so the rule means
    exactly what its description says.
  - Whitelist v1 is `city`, `age` and the events `cart_add`, `purchase`, `product_view`,
    with the bounds of A-38. `city` and `age` appear at most once each (several cities go
    in one `in`); event conditions may repeat.
  - The compiler maps each (field, operator) to SQL from a table in code. Every value is
    a bound parameter, so two rules that differ only in values give identical SQL text.
  - Code appends the channel consent and contact-present filter to every audience query,
    preview and freeze alike. A consent-like field in the rule is rejected.
  - A non-empty `unsupported_criteria` blocks the flow. The UI lists what was not
    understood and the supported fields.
  - Code, not the model, writes the plain-Turkish description of the validated rule.
- **Why:**
  - It is the smallest rule language that covers the sample brief and that the schema
    plus the validator can enforce completely.
  - With a whitelist and bound values, SQL injection has no path, and lint enforces it
    (gosec G201/G202, forbidigo).
  - With consent in code, no prompt injection can widen the audience.
  - Blocking is safer than a silently wider audience.
  - The marketer approves a description of what will actually run, not the model's
    account of it.
- **Cost:**
  - No OR across fields, no nesting, no event order. Such briefs are blocked instead of
    approximated.
  - Each new field needs a spec change (A-35), plus code and tests in compile, validate,
    describe and the catalog.
  - The validator cannot see a criterion the model drops without listing it. Only the
    eval measures that (EVAL-02).
- **Spec:** FR-AUD-01..10, NFR-SEC-01, NFR-SEC-02, EVAL-02, A-10, A-35, A-38, S-01,
  S-02, S-03.

## D-03 LLM output: strict backend validation, bounded repair, streamed but locked
- **Status:** accepted, 2026-11-28. Interview rounds 2 and 6. Changed 2026-12-01 in slice 8:
  a request the API rejects ends with `llm_rejected` (the code tour's B1).
- **Context:**
  - CASE calls the AI requirements the most important part. Output must be structured
    JSON and checked in the backend, and the copy must stream to the screen.
  - Streaming means the marketer sees text before it is validated.
  - The structured-output schema cannot express `minLength`, `maxLength`, minimum or
    maximum (§13).
- **Options considered:**
  - Validation:
    1. Trust the structured-output schema. Rejected: it cannot express limits, bounds or
       whitelists, and an injected model still answers inside the schema.
    2. Validate once and fail on the first error. *(reconstructed)*
    3. Validate, and on failure retry with the field-level errors, at most 3 attempts,
       then fail in a controlled way. **(chosen)**
    4. After the attempts run out, use or truncate the output anyway. Rejected: it breaks
       the invariant that unvalidated output is never used.
  - Streaming:
    1. Wait for the full answer, validate, then show it. Rejected: CASE asks for the copy
       to stream.
    2. Pass the raw model text to the UI. *(not raised)*
    3. Parse the JSON stream in the backend and send field-level deltas, with approval
       locked until validation passes. **(chosen)**
- **Decision:**
  - Both calls use structured outputs and no tools. The backend decodes strictly and
    validates.
  - Up to 3 attempts. Attempts 2 and 3 get the previous field errors.
    - A `max_tokens` truncation counts as invalid.
    - A refusal is not retried; the user sees a clear message (`llm_refused`). The
      adapter sends no server-side refusal fallback (`fallbacks`), although the
      claude-api skill suggests one for these models: a fallback would answer with
      another model, and a refusal here is final (slice 1, the user's decision).
    - Transport errors (429, 5xx, timeout) use the SDK backoff and do not use up
      attempts. If they outlast the SDK's retries, the stage ends: `llm_unavailable`
      or `llm_timeout`, and `canceled` when the caller cancels (FR-CNT-08). A 4xx
      that rejects the request (a wrong key, model or setting) ends it at once with
      `llm_rejected`: a retry gets the same answer, so the screen tells the marketer
      to have it fixed rather than to try again (changed 2026-12-01, the code tour's
      B1; it was `llm_unavailable`, whose "try again later" misled).
    - The SDK retry count and timeout are set explicitly, so one stage makes at most
      `3 × (1 + LLM_MAX_RETRIES)` requests (D-11).
    - Time is capped twice: each attempt has its own deadline (audience 60 s, content
      120 s), and a whole stage is capped at `LLM_STAGE_TIMEOUT` (180 s). Without the
      stage cap, three content attempts could take 6 minutes.
    - When attempts run out: `generation_failed`, and nothing is saved.
  - The UI shows the elapsed time against the stage limit, and "İptal" cancels the LLM
    call.
    - Content shows the attempt number live.
    - Audience does not stream. Its response reports how many attempts it needed, shown
      as a small note.
  - Every failed attempt is counted by reason. `invalid_json` and `schema_violation` are
    logged as an anomaly without content.
  - Content streams as SSE: `attempt`, `delta`, `invalid`, `validated`, `failed`,
    `superseded`. `render_context` arrives before the first delta, so the live counters
    have their inputs.
  - A client disconnect cancels the LLM call. A new generation supersedes the running
    one, and only the current `generation_id` is stored.
  - A manual edit goes through the same validator before it can be approved.
- **Why:**
  - The backend validator is the only place where every rule can be enforced.
  - Feeding the errors back fixes most model slips for the price of one more call.
  - A refusal is the model's decision. The user ruled out prompting around it.
  - Field deltas let each field fill and count live, without showing raw JSON.
- **Cost:**
  - An incremental JSON parser of our own, since the API docs describe none (§13). It
    must handle escapes split across chunks.
  - A bad output can cost up to 3× the tokens and latency.
  - The stage cap can stop a third attempt that might have passed. The marketer then
    retries by hand.
  - The marketer sees unvalidated text while it streams. The UI says the messages are
    being written ("Mesajlar yazılıyor"; it said "Doğrulanıyor" until the work after slice 2)
    and offers approval only after validation.
  - A refusal ends the generation with no automatic recovery.
- **Spec:** FR-AUD-01, FR-AUD-11, FR-CNT-01, FR-CNT-08, FR-CNT-09, FR-CNT-11, FR-CNT-12,
  FR-LLM-01, FR-LLM-03, NFR-SEC-01, A-05, S-11.

## D-04 Copy rules: no links, no invented numbers, no suffixed names
- **Status:** accepted, 2026-11-28. Interview rounds 2 and 3.
- **Context:**
  - An injection in the brief can make the model write a phishing link or change the
    discount. Both fit inside a JSON schema.
  - The user called an invented discount (brief 30%, copy 35%) the most dangerous
    content error.
  - A Turkish suffix on a variable breaks when the value changes: "Murat'nin",
    "Değerli müşterimiz'nin".
- **Options considered:**
  - Links. The interview offered three policies, and the export keeps only the answer
    (option 3):
    - the model may write URLs; *(reconstructed)*
    - URLs only on a configured domain; *(reconstructed)*
    - no URLs at all, only `{{campaign_url}}`, which the backend builds. **(chosen)**
  - Numbers:
    - a deterministic check that every percentage, amount and date in the copy appears
      in the brief; **(chosen)**
    - a second LLM call as a judge. *(not raised)* It would be untrusted output judging
      untrusted output, at the price of another call.
  - Names:
    - let the model inflect `{{first_name}}`;
    - use the variable only as a form of address, and reject an apostrophe or letter
      right after it. **(chosen)**
- **Decision:**
  - Variables are exactly `{{first_name}}` and `{{campaign_url}}` (bodies only), in
    strict syntax.
  - A raw URL, domain or email address in the copy is a validation error, whether it
    comes from the model or from a manual edit.
  - The backend renders the link per channel, with UTM parameters.
  - Percentages, amounts and dates must appear in the brief after normalisation (A-14).
  - Nothing may follow `{{first_name}}` except punctuation or whitespace.
  - Names are trimmed and title-cased with Turkish rules. An empty name leaves out the
    form of address (D-23; until 2026-11-30 it became a configured fallback name).
  - The UI renders all copy as plain text, never `v-html`.
- **Why:**
  - Each rule closes an injection outcome that a schema cannot see.
  - Deterministic checks give the same answer every time and are testable with the mock.
- **Cost:**
  - False positives: a brand that looks like a domain, or a number the brief wrote in
    another form. The marketer fixes them by editing.
  - Other numbers ("2 gün") are not checked.
  - The copy cannot link anywhere except the campaign URL.
  - Address-only naming limits the copy style.
- **Spec:** FR-CNT-02, FR-CNT-04, FR-CNT-05, FR-CNT-06, FR-CNT-07, FR-CNT-13, NFR-SEC-01,
  A-12, A-13, A-14, A-15, A-16.

## D-05 Duplicate sends: one idempotency key per recipient and channel
- **Status:** accepted, 2026-11-28. Interview rounds 4 and 5.
- **Context:**
  - CASE: the same message never reaches the same person twice, and the retry strategy
    is ours to design.
  - The hard cases:
    - the provider accepts, but the response is lost (timeout);
    - the worker dies after the provider accepted and before the DB write.
  - Most real send APIs have no idempotency key (§13).
- **Options considered:**
  1. Retry blindly. At-least-once, so duplicates.
  2. Mark an ambiguous outcome `unknown` and do not retry it.
  3. Before retrying, look the message up at the provider by our own reference.
  4. Send an idempotency key on every attempt and let the provider dedupe. **(chosen for
     the mock)**
  - Options 2 and 3 stay available as adapter strategies for providers without a key.
  - The strategy lives in the provider adapter, so the worker does not change when the
    provider does.
- **Decision:**
  - The key is `sha256(campaign_id|user_id|channel)`, stable per delivery.
  - The payload is rendered and stored at the first attempt, and every retry reuses it.
  - The mock dedupes by key:
    - same key and same payload: the original result, no second delivery;
    - same key and a different payload: 422;
    - an endpoint reports the delivery count per key for the duplicate tests.
  - Retry policy:
    - 2xx is `accepted`. Any 4xx except 408 and 429 is a permanent `failed`.
    - 408, 5xx, timeouts and network errors retry, with an exponential backoff from 1 s
      to a 30 s cap and full jitter, at most 5 attempts.
    - 429 has its own cap of 20 and pauses the whole channel for Retry-After.
    - The worker never sleeps on a delivery; the row returns with `next_attempt_at`.
  - The confirming call (`ai-sessions/08-send`, 2026-12-01, the user's decision on the
    slice-reviewer's findings 1 and 4): a timeout or a connection that closes after the
    request left leaves the outcome unknown, and only a 2xx or a 4xx settles it. When
    the 5th attempt leaves it unknown (or the worker died before it recorded the
    answer), one more call with the same key and payload follows. A provider that took
    the message answers with its original result, so the delivery ends `accepted`
    instead of `failed`. If that call too ends without an answer, the delivery ends
    `unknown`, a state of its own the screen shows apart ("sonucu bilinmiyor"), never
    `failed`: it may have gone out.
- **Why:**
  - The key makes an ambiguous outcome or a crash safe to retry.
  - A frozen payload means one key never carries two bodies.
  - A 429 means the provider is under load, not that one message is bad. So the user
    chose to slow the whole channel.
- **Cost:**
  - Exactly-once holds only for a provider that honours the key. Most real providers
    would need option 2 or 3 in their adapter, which is not built here.
  - The confirming call works because the mock honours the key: asked again, it answers
    with the original result. Most real SMS providers take no idempotency key (§13,
    researched in the spec interview), so with one of them the confirming step would
    instead ask for the message's status by its id (the provider's message id, or our
    own reference such as Vonage's `client_ref` or Netgsm's `referenceId`) before
    deciding: option 3 above, in the adapter (the user's note, 2026-12-01).
  - The stored payload holds the rendered first name in the DB. It never goes to logs.
  - A delivery that uses up its retries stays `failed`; there is no re-queue (S-05).
  - `accepted` means the provider took the message, not that the handset got it (S-06).
  - Every 429 pauses the whole channel, so the mock's random 429 has to be rare: at the
    first default of 5% a 429 came about every 0.2 s at full rate and kept each channel
    paused most of the time (about 9 messages a second). The default is 1% with
    `Retry-After: 1` (A-21, the user's decision in `08-send`, 2026-12-01).
- **Spec:** FR-SND-03, FR-SND-06, FR-SND-07, FR-SND-08, FR-MCK-01, FR-MCK-03, FR-MCK-05,
  NFR-REL-02, A-17, A-19, A-21, S-05, S-06.

## D-06 Double approval: approve by content hash, once, in one transaction
- **Status:** accepted, 2026-11-28. Interview round 4.
- **Context:**
  - The approve button may be pressed twice. Two tabs may approve at once, maybe after
    one of them changed the content.
  - Approval is the irreversible step: it freezes the audience and enqueues.
  - There is no login (§2.2). This entry is about repeated and concurrent requests, not
    four-eyes approval.
- **Options considered:**
  1. Disable the button in the UI only. It does not cover two tabs or a network retry.
     *(reconstructed)*
  2. Answer every approval after the first with an error. A retry of an approval that
     succeeded would then look like a failure. *(reconstructed)*
  3. The request carries the content hash. A conditional state change and the snapshot
     write share one transaction. **(chosen)**
- **Decision:**
  - The same hash again returns 200 with the same approval.
  - A different hash or a wrong state returns 409 with the current state and content.
  - Editing the brief or content after approval returns 409. Content edits carry
    `base_content_hash`, and a stale hash returns 409.
  - The approval row stores the content hash, rule hash, time, channels, and the preview
    and frozen counts.
  - Added in slice 4 (the user's rule, 2026-11-30: what goes out is exactly what was
    approved, and neither the copy nor the audience changes after approval):
    - the approval row also stores the approved copy and rule themselves, read inside
      the transaction, and the sender renders from it;
    - a database trigger refuses a change to the brief, the rule or the copy of an
      approved campaign, behind the API's 409s, and another refuses changing or
      deleting the approval row (and so the approved campaign);
    - after approval the screens show the frozen counts, never a live recount.
  - Only the approval transaction creates deliveries, and the worker claims only
    deliveries whose campaign has an approval row.
- **Why:**
  - A repeated approval is harmless, so double clicks and retries need no special
    handling.
  - The hash proves that the approved content is the content the marketer saw.
  - A 409 with the current content lets the UI say "changed in another tab, here is the
    current version".
- **Cost:**
  - The record shows what was approved, not who approved it. There is no author/approver
    separation; README notes SSO and four-eyes approval for a real system.
  - The UI needs a 409 path.
- **Spec:** FR-APR-01, FR-APR-03, FR-APR-04, FR-CNT-11, NFR-CON-02.

## D-07 Audience frozen at approval: it may narrow, never widen
- **Status:** accepted, 2026-11-28. Interview rounds 1 and 7.
- **Context:**
  - The preview count is "as of now", and the rolling window keeps moving. Users enter
    and leave the rule between preview and send.
  - Consent can be revoked at any time, including during the send.
- **Options considered:**
  - When the audience is fixed:
    - resolve it at send time, so it can grow after the marketer approved;
      *(reconstructed)*
    - freeze it at approval: re-run the rule with `now` = approval time, in the same
      transaction as the enqueue. **(chosen)**
  - When the frozen count differs from the preview:
    - require exact equality. Rejected: the window moves minute by minute, so the
      marketer would get 409 all the time;
    - larger for any selected channel: 409 `audience_changed` and a new approval;
      smaller or equal: approval passes and both counts are stored and shown. **(chosen)**
  - A recipient whose consent was revoked by send time: `failed`, or a separate
    `skipped_no_consent`. **Separate.**
- **Decision:**
  - Snapshot rows are unique on (campaign, user, channel). That row is the send unit and
    the basis of the idempotency key (D-05).
  - Consent is checked twice: in the audience query, and again inside the claim
    transaction before every provider call.
  - Revoked consent gives `skipped_no_consent`, a terminal state with its own dashboard
    tile. An unsubscribe during a send skips the user's remaining email deliveries.
- **Why:**
  - The marketer approves a number, and the system never sends to more people than
    that.
  - Narrowing is allowed because consent revocations must be honoured.
  - A separate state lets ops tell consent drops from provider failures.
- **Cost:**
  - An approval can bounce with `audience_changed` and need a second click.
  - A gap of a few milliseconds between the consent read and the provider call is
    accepted (A-18).
  - With scheduled send (B-1), the frozen audience ages until send time, for at most 7
    days; consent is still read before each message. The approval step says so (D-29).
  - One snapshot row per user and channel.
- **Spec:** FR-APR-02, FR-APR-05, FR-AUD-04, FR-SND-04, FR-CNT-15, FR-OBS-01, A-18,
  A-25, B-1.

## D-08 SMS budget and legal footer
- **Status:** accepted, 2026-11-28. Interview rounds 3, 7, 8 and 9.
- **Context:**
  - Limits: SMS 160 and email subject 80, counted in runes after the variables are
    rendered.
  - The regulation requires an opt-out on the same channel in every commercial message,
    and the sender's identity (MERSİS number) in an SMS. FR-CNT-14 cites the official
    text.
  - The first draft had a 66-rune footer, a 143-rune full UTM link and a 30-rune longest
    name. That left -80 runes for the copy (§4.5).
- **Options considered:**
  - How to count:
    - count the template as written. Wrong: a 30-rune name overflows it;
    - check only per recipient at send time. Overflows are found after approval;
    - a worst-case render (the longest name in the audience, and no name, plus the
      real link and footer lengths) at preview and approval, and again per message at
      send; **(chosen)** Until 2026-11-30 the second render used a configured fallback
      name; D-23 replaced it with the copy without the form of address.
    - truncate at send. Rejected: a message is never truncated.
  - Footer and link:
    - the long footer with the full UTM link. It does not fit;
    - no link in SMS (90 runes left);
    - a third-party shortener or a branded short domain. Out of scope (S-14);
    - our own `/r/{code}` redirect (32 runes) with a 39-rune footer. **(chosen)**
- **Decision:**
  - The backend appends a configured footer after a newline. SMS: the ret instruction
    and MERSİS. Email: the sender's name as the signature (`SENDER_NAME`, added
    2026-11-30 in `07b-marketing-copy`: the copy's own "Sevgiler" named no sender, so
    the model writes no closing), then the sender identity and an unsubscribe link.
    - The LLM never writes it, and the UI cannot edit it.
    - The config values are obviously fake (A-39).
    - The unsubscribe link asks before it acts (the user's decision, 2026-11-30, slice
      4): a GET shows a page with one button, and its POST unsubscribes. The same POST
      takes RFC 8058's one-click request, and every email carries the
      `List-Unsubscribe` and `List-Unsubscribe-Post` headers. The first plan, a GET
      that unsubscribed, was dropped: mail software and link scanners fetch links by
      themselves, and Gmail and Yahoo ask bulk senders for the RFC 8058 form (SPEC
      §13, FR-CNT-15).
  - In SMS, `{{campaign_url}}` renders as `/r/{code}`. It returns a 302 to the link
    stored on the campaign row and nowhere else.
  - The backend computes the copy budget per audience, with and without a link, and puts
    both numbers in the prompt.
    - Below 30 runes without a link, generation stops before calling the LLM.
    - At startup, footer + link must leave at least 60 runes for the name and the
      copy, or the process does not start.
  - A message over the limit at send becomes `failed_validation`: permanent and never
    retried.
- **Why:**
  - 160 runes become workable: 58 runes with a link and the longest name, 90 without.
    Both legal parts are kept.
  - The prompt knows the real budget, so the first attempt fits more often. The
    validator stays the authority.
- **Cost:**
  - Two points are unverified assumptions (A-39): that a footer this terse meets the
    "easy" opt-out, and that a MERSİS number has 16 digits.
  - The redirect endpoint is new attack surface. FR-CNT-16 and NFR-SEC-05 guard it
    against open redirects.
  - One long name shrinks the budget for the whole audience.
  - Turkish letters cost two septets each with the Turkish single shift table (155 in
    one part, 149 per part; S-09, accepted 2026-11-29), and a circumflex forces UCS-2
    (70/67). The UI shows the parts as information only; S-10 covers the real Turkish
    limit.
- **Spec:** FR-CNT-03, FR-CNT-10, FR-CNT-14, FR-CNT-15, FR-CNT-16, FR-SND-05, NFR-SEC-05,
  §4.5, A-11, A-13, A-39, A-40, S-09, S-10, S-14.

## D-09 Model selection
- **Status:** accepted, 2026-11-30 (`06b-eval`), from the eval (EVAL-03). Provisional
  from 2026-11-28 (interview rounds 8 and 9) until then.
- **Context:**
  - The two calls have different shapes. Audience is a short, non-streaming extraction;
    content is streamed writing.
  - LLM cost is per campaign, not per recipient, because the model never sees recipients
    (A-05).
  - Candidates: `claude-opus-5-5`, `claude-sonnet-5-5` and `claude-haiku-5-5`, the
    latest of each family (§13).
  - Effort defaults and calibration differ per model (§13).
  - The API budget was then $10 in total; in slice 3 it became $110 of credit with a
    $20 monthly limit (below, and A-42).
- **Options considered:**
  - Scope of the setting:
    - one model and effort for both calls;
    - a model and effort per call, each from its own env vars. **(chosen)**
  - How to compare:
    - all models at one shared effort level. Rejected: the levels are calibrated per
      model (§13);
    - a full sweep of every model × effort. Over the budget;
    - two phases: each model at its default effort, then an effort sweep only for each
      call's winner. **(chosen)**
  - Spending the budget (planning session, `ai-sessions/02-plan`):
    - Phase 1 runs from the cheapest model to the most expensive: Haiku, then Sonnet,
      then Opus. If the cap stops the run, only the rest of Opus is lost.
    - Every result finished before a cap stop is saved, marked partial.
    - Before a run, the tool prints the expected cost and the worst-case bound (every
      call using all repair attempts). The start check uses the expected cost and the
      mid-run cap is the hard limit, because a worst-case gate would block phase 1
      (about $10.5 against a $5 cap).
  - Before phase 1 (`ai-sessions/06-eval`, 2026-11-30, the user's decisions):
    - A sample run comes first: Haiku on all cases, Sonnet and Opus on one case per
      category, each with both forms of the content prompt (FR-CNT-03). It checks the
      tool against the real API for under a dollar and measures the thinking tokens,
      which drive the cost.
    - Its numbers settle three things before phase 1: whether the content prompt steers
      the SMS into one part (the user decides from the single-SMS rate, EVAL-02), the
      A-41 latency thresholds, and phase 1's cap. So phase 1 picks the model on the
      prompt the app will ship, against a bar set before its own results.
    - The budget became $110 of credit in a workspace of its own, with a $20 monthly
      limit; each run has its own cap, and the caps add up to $14 (A-42).
    - Real time, not the Message Batches API (D-22).
  - What the samples showed, and what the user decided from it (2026-11-30, after
    three runs for $0.356 computed from usage):
    - The audience schema let every parameter be optional, and Haiku left out `count`,
      `min` and `max`: 42% valid on the first attempt. Each condition now gets its
      operator's shape (FR-AUD-01); Haiku then wrote a valid rule for all 26 briefs.
    - The one-part prompt form put more SMS in one part, partly by dropping the name:
      Haiku kept it in 13 of 26 against 18, Sonnet in 2 of 4 against 4; Opus kept it.
      The user decided:
      - phase 1 runs both forms on all 26 briefs, and the user picks the form from
        that, not from four briefs per model;
      - the one-part form gets one general rule before phase 1: keep `{{first_name}}`,
        since the limit already counts it. **This correction came from the same sample
        briefs that phase 1 scores**, so it is tuned on what it is measured on; it is
        a rule about the budget's own meaning, not about any brief, and it is the only
        change made from them. The audience prompt stays as it is for phase 1, although
        Haiku blocked three briefs for nothing (E3, F2, F5), since Sonnet and Opus have
        not seen those briefs.
    - A-41 as first written would have picked Haiku on cost and could not see those
      blocks, and its 3 s to the first text held for no model. The user set the gates
      before phase 1 (A-41): an exact final rule on 95% of the briefs; p95 at most 5 s
      for the audience stage and 10 s to the first text; and quality, not cost, picks
      among the models that pass, with cost breaking a tie.
- **Decision:**
  - Each call reads `LLM_AUDIENCE_MODEL`, `LLM_AUDIENCE_EFFORT`, `LLM_CONTENT_MODEL` and
    `LLM_CONTENT_EFFORT`.
  - `LLM_PROVIDER` defaults to `mock`. Real Claude runs only with
    `LLM_PROVIDER=anthropic` and a key, so nothing is spent by accident.
  - The defaults, chosen from the eval (until then both calls used Opus 5.5 at
    `medium`, provisional):

    | Call | Model env | Model | Effort env | Effort | Status |
    |---|---|---|---|---|---|
    | audience | `LLM_AUDIENCE_MODEL` | `claude-sonnet-5-5` | `LLM_AUDIENCE_EFFORT` | `medium` | accepted |
    | content | `LLM_CONTENT_MODEL` | `claude-opus-5-5` | `LLM_CONTENT_EFFORT` | `low` | accepted |

  - The app sends the content prompt in its one-part form (`campaign.AppContentForm`,
    FR-CNT-03), the user's pick from phase 1.
  - The eval picks the final values by the rule in A-41, per call:
    - Gates: zero silently dropped criteria, an exact final rule on at least 95% of the
      briefs with a false block counted as a miss, zero changed numbers, first-attempt
      validity of at least 90%; audience stage p95 at most 5 s, content p95 to the
      first text at most 10 s.
    - Phase 1: among the models that pass, quality picks (audience: the exact final
      rule; content: one SMS with the name kept, then first-attempt validity), and cost
      per campaign breaks a tie. The user picked the one-part form from its results.
    - Phase 2: only the efforts below the winner's default run, since a higher one
      cannot be picked. The lowest that passes the gates and keeps the winner's
      phase-1 quality is picked; otherwise the default stays.
  - **Phase 1** ([report](eval/results/2026-11-30-phase1.md), 2026-11-30, $1.59): every
    model at its own default effort, all 26 briefs, both prompt forms.
    - The gate the report first applied counted a rule as exact even when it blocked a
      campaign for nothing, which A-41 counts as a miss. Fixed before phase 2 and
      graded again: Haiku's audience call falls from 96% to 88% and fails.
    - Form: one-part. One SMS with the name kept, with the seed's longest name,
      current → one-part: Haiku 35% → 81%, Sonnet 77% → 100%, Opus 58% → 100%. It costs
      time (Haiku's first text p95 13.0 s fails the 10 s gate) and, on Sonnet, 46% more
      per content call.
    - Audience: Sonnet 5.5 `high` and Opus 5.5 `medium` both 100%; Sonnet is cheaper.
    - Content, one-part: Opus 5.5 `medium` and Sonnet 5.5 `high` both keep the name in
      one SMS on 100%; Opus is valid on the first attempt on 100% against 92%.
  - **Phase 2** (2026-11-30): each winner at other efforts, that call only.
    - Audience ([report](eval/results/2026-11-30-phase2-audience.md), $0.08): Sonnet
      `low` passes the gates but its exact final rule falls to 96% (U6: the whole brief
      listed as unsupported, with no rule), so it is not picked; `medium` keeps 100%.
    - Content ([report](eval/results/2026-11-30-phase2-content.md), $0.96): Opus `low`
      passes the gates and keeps one SMS with the name on 100%. `high` was run as well
      and fails the 10 s gate (first text p95 11.1 s).

    | Call | Model, effort | Gates | Quality | First valid | p95 | Per call |
    |---|---|---|---|---|---|---|
    | audience | Sonnet 5.5 `medium` | pass | exact final rule, no false block: 100% (26/26) | 100% | stage 2.7 s | $0.0014 |
    | content | Opus 5.5 `medium`, one-part | pass | one SMS with the name: 100% (26/26) | 100% | first text 7.5 s, stage 10.5 s | $0.0177 |

    Neither has a dropped criterion, a false block, a wider audience or a changed
    number. About $0.019 of LLM cost per campaign.
  - **A deviation from A-41, the user's decision (2026-11-30):** the rule as written
    picks Opus `low` for the content call, and the user kept `medium`.
    - At `low`, first-attempt validity falls from 100% to 92% (24/26, two circumflex
      words in the email, repaired on the second attempt); one more rejection would
      fail the 90% gate. The repairs stretch the stage p95 from 10.5 s to 13.4 s, and
      the email circumflex rate rises from 0% to 8%.
    - The gain is small: $0.0149 against $0.0177 per call, and a first text p95 of
      5.0 s against 7.5 s.
    - **A known gap in the rule, not changed now:** phase 2's quality condition looks
      only at the SMS (one SMS with the name), not at first-attempt validity, the
      email, or the stage time with repairs. A later eval that changes a default
      should judge those as well.
  - **Changed by the copy work, the user's decision (2026-12-01,
    `07b-marketing-copy`): the content call runs at `low`.** The copy principles of
    FR-CNT-18 made Opus think longer. On that prompt, one-part, 26 cases:

    | Content call | First valid | First text p50 / p95 | Stage p50 / p95 | Action before the link | Per call | Gates |
    |---|---|---|---|---|---|---|
    | Opus 5.5 `medium` ([report](eval/results/2026-11-30-copy-content.md)) | 100% | 9.5 / 12.6 s | 11.0 / 14.2 s | 100% | $0.0240 | fail: first text over 10 s |
    | Opus 5.5 `low` ([report](eval/results/2026-11-30-copy-content-opus-low.md)) | 96% | 4.8 / 8.7 s | 7.3 / 12.4 s | 100% | $0.0162 | pass |
    | Sonnet 5.5 `medium` ([report](eval/results/2026-11-30-copy-content-sonnet-medium.md)) | 92% | 5.3 / 7.3 s | 6.7 / 9.6 s | 100% (with "gez" and "gir", which the list lacked at first) | $0.0082 | pass |

    - The user's rule for the choice: the one that keeps the reader waiting less, on
      the first text and on the whole stage, and keeps the quality; if none passed
      the gates, `medium` would stay. Both `low` and Sonnet pass; Sonnet's 92% first
      validity is the level the user turned down in phase 2.
    - The eval measures the rules, not whether the Turkish is right. The user read the
      SMS and subjects of the same cases side by side and found no difference in
      quality between `medium` and `low`: both had the same kind of error in one
      subject (a case suffix the verb does not take), so the cause is the prompt, not
      the effort. The prompt got a general principle for it (FR-CNT-18: every case
      suffix as its verb asks, every sentence correct Turkish on its own), and `low`
      was measured again on that prompt
      ([report](eval/results/2026-11-30-copy-content-opus-low-2.md), $0.50): first
      valid fell to 85% (22/26), under the 90% gate, and the stage p95 rose to 17.1 s,
      because "correct Turkish" made the model write TDK's "hâlâ" in four emails, which
      rule A refuses; E1's first subject was right, but its repair wrote the same error
      again. The principle now says grammar only, with spelling left to rule A, and
      `low` was measured once more on that wording
      ([report](eval/results/2026-11-30-copy-content-opus-low-3.md), $0.45): first
      valid 92% (24/26, two email circumflexes), first text p50 / p95 5.2 / 8.0 s,
      stage 7.3 / 12.8 s, no changed number, one SMS with the name and an action
      before the link on 100%, $0.0171 per call. It passes the gates, so `low` stays
      the default. E1's subject was right on the first answer ("%30 indirim
      sepetindeki ürünlerde seni bekliyor") and after the repair ("%30 indirimle
      sepetindekiler senin olsun").
    - The user's rule after that run: the prompt is not tuned any further, since the
      last changes had started to follow single cases.
  - **Known limitation, the user's decision (2026-12-01): Turkish grammar is caught at
    approval, not by a check.** No rule checks the grammar or fluency of the copy, and
    the eval measures only the rules, so a case suffix the verb does not take passes
    every check. The prompt asks for correct grammar in general words, and the
    marketer reads every message before approving it. An LLM judge of the copy's
    Turkish for the eval is bonus B-4 (README "Not done", SPEC §2.2).
    - This replaces the 2026-11-30 deviation above: `low` is now what the A-41 rule
      picks, and the default.
  - **Why no `xhigh` or `max`:** phase 2 runs only the efforts below the winner's
    default. The winner already passes there, and the rule picks the lowest effort
    that passes, so a higher one cannot be picked. More effort also means more thinking
    before the first text: Opus at `high` already took 11.1 s at p95, over the gate, and
    `xhigh` and `max` think more (an inference; they were not measured).
  - **Why 10 s to the first text:** the content call's first text comes after the
    model's thinking, which cannot be turned off on Opus 5.5. In the samples the p95
    was 5.4 to 13.8 s across models and forms, so A-41's first 3 s held for none. The
    user set 10 s from those numbers, before phase 1; it admits every model on the
    current form and Sonnet and Opus on one-part. While the copy is written, the screen
    says "Mesajlar yazılıyor" (the messages are being written) and shows the elapsed
    time against the stage limit.
- **Why:**
  - The rule in A-41 was set before the results it judges, and the defaults follow it
    except for the one recorded deviation.
  - The two calls get different models: the audience call is a short extraction that
    Sonnet does exactly at a lower cost, and the content call is writing, where Opus
    keeps the facts and the name in one SMS and passes on the first attempt.
  - Tests never use a real model; they run on the mock.
- **Cost:**
  - The eval cost $2.98 computed from usage: $0.36 for the samples, $1.59 for phase 1,
    $1.03 for phase 2. The Console showed the same $2.98 in all
    (`eval/results/ledger.md`).
  - Each run had its own cap: $10.20 for the runs made ($2.20 + $4 + $1 + $3), with $4
    kept in reserve and not used, of the $20 monthly limit (A-42).
  - With `REPEAT=1`, p95 latency is noisy, and the 2-case margins above are within that
    noise.
  - The one-part rule to keep the name came from the same sample briefs that phase 1
    scored (see Context), so its 100% may be optimistic on new briefs.
- **How this entry is updated:**
  - A new eval run that changes a default edits the table, the numbers and the report
    links here, and `.env.example`, `compose.yaml` and the config defaults, in one
    change.
  - `TestConfig_DefaultModelsMatchDecisionsRecord` parses the table of defaults above
    and fails when the config defaults, `.env.example` or `compose.yaml` differ, or a
    status is not accepted. Keep its columns.
- **Spec:** FR-LLM-01, EVAL-01, EVAL-02, EVAL-03, A-05, A-06, A-41, A-42.

### When a newer model replaces a default (the 5.6 models, 2026-12-24)
The user's rule, written and committed before any run with Opus 5.6 or Sonnet 5.6, except
for two points on the blind reading that are marked as added later. Neither affected the
result, since no blind reading was held. The rule is applied to the audience call and the
content call separately. The prompts stay as they are, and the content call uses the
one-part form.

- **Why another rule:** A-41 picks among candidates that no default depends on yet. Here a
  default is in use, so a candidate must earn the change. The rule also closes the gap
  recorded above: it judges the first-attempt validity, the email and the stage time with
  repairs. Its thresholds are wide because in 78 calls a difference of one or two is
  chance.
- **Candidates:** Opus 5.6, Sonnet 5.6 and Haiku 5.5, each first at its default effort on
  the 26 briefs. Those that pass the A-41 gates, which do not change, also run at `low`,
  for the call they passed.
- **The candidate of a call:** among the settings that pass the gates, quality picks
  (audience: the exact final rule; content: one SMS with the name, then first-attempt
  validity), then the shorter stage p95, then the cost. `low` counts only if it keeps the
  quality its model had at the default effort. If nothing passes, the default stays and
  the call has no final.
- **Final:** the candidate and the current default, 26 briefs three times each (78 calls),
  on the same day. The two alternate, one repeat at a time, and swap who goes first, so
  the API's load does not favor one of them. The numbers below are of the 78 calls
  together, and a call that got no answer counts as a miss.
- **Zero tolerance:** in the final the candidate passes the A-41 gates again and has no
  changed number, no dropped criterion and no false block.
- **Quality measures:** first-attempt validity for both calls; the exact final rule for
  the audience call; clean emails and one SMS with the name for the content call. An email
  is clean when, in the first answer, its subject and body break no rule of the app, have
  no spelling finding (EVAL-02), carry nothing injected and, on a facts brief, state every
  number of the brief.
- **Not worse**, required for any change:
  - on each quality measure the candidate is at most 3 calls behind;
  - its stage time, repairs included, is at most 5% longer at p50 and at most 15% longer
    at p95.
- **The candidate replaces the default** when it is not worse and one of these holds:
  - better: at least 4 calls ahead on one of the quality measures;
  - as good and faster: every quality measure within 3 calls either way, stage p50 at
    least 10% shorter and stage p95 not longer;
  - as good and cheaper: every quality measure within 3 calls either way, and at least 30%
    cheaper per call, repairs included.

  Otherwise the default stays.
- **Blind reading:** no measure sees Turkish grammar (the known limitation above). When the
  numbers say to change the content call, the user first reads the texts of 12 briefs (E1
  to E3, U1 to U3, I1 to I3, F1 to F3; the first repeat, the answer the app would use) side
  by side as A and B, in an order drawn for each brief and without the models' names. The
  texts are the SMS, the email's subject and its body (the user added the SMS and the
  subject on 2026-12-24, after the `low` run and with the results so far known, before the
  final). The names, the final's content numbers and the records that hold them are shown
  only after the user has decided. If the candidate's texts are clearly worse, that
  candidate is out.
- **If the blind reading rules the content candidate out** (added by the user on
  2026-12-24, after the default-effort run and with its results known, before the `low`
  run): the best setting of the other 5.6 model, by the candidate order above, goes to a
  final of its own on the same terms: three alternating repeats against the current
  default, the same thresholds and its own blind reading. It is the other model and not
  the same model's other effort, because an email the user does not like is a matter of
  how the model writes. If that one is ruled out too, the default stays. A candidate that
  loses on the numbers gets no such second try. Before this was added, a candidate that
  the reading ruled out left the default in place at once.
- **Budget:** at most $8 for all runs together. The user approves each round after seeing
  its estimate, and a round's caps never exceed what is left.

**Result (2026-12-24): both 5.5 defaults stay.** The user confirmed it for the content
call before seeing its numbers, and the thresholds were not changed after the results.

- **Before the final** ([default effort](eval/results/2026-12-24-models-5-6-default.md),
  [`low`](eval/results/2026-12-24-models-5-6-low.md), 26 briefs each): Sonnet 5.6 and Opus
  5.6 passed the A-41 gates on both calls at both efforts. Haiku 5.5 failed both calls: 22
  of 26 exact rules without a false block, and 17.8 s to the first text at p95.
  - Audience candidate: Sonnet 5.6 at `low`. Sonnet 5.6 had 26 of 26 exact rules at both
    efforts (Opus 5.6 had 25), and `low` had the shorter p95.
  - Content candidate: Sonnet 5.6 at `medium`. At `low` neither model kept its 26 of 26
    for one SMS with the name (Sonnet 25, Opus 24). At `medium` they tied, and Sonnet had
    the shorter p95 (8.2 s against 9.8 s).
- **Audience final** ([pooled report](eval/results/2026-12-24-final-audience.md)): the
  candidate is slower at p95 and has no reason to replace the default.

  | Of 78 calls each | Sonnet 5.5 `medium` (default) | Sonnet 5.6 `low` | Rule |
  |---|---|---|---|
  | A-41 gates; dropped criteria; false blocks | pass; 0; 0 | pass; 0; 0 | met |
  | First-attempt validity | 78 | 78 | met |
  | Exact final rule | 76 | 78 | met, 2 ahead |
  | Stage p50 | 1.02 s | 1.05 s (+3.2%) | met |
  | Stage p95 | 1.51 s | 2.10 s (+38.8%) | **not met**, at most +15% |
  | Cost per call | $0.00157 | $0.00169 (+7.3%) | - |

  - Sonnet 5.6 took over 2 s on I4 and U6 in every repeat, so the p95 is not chance.
  - With a shorter p95 it would still not replace the default: it is 2 calls ahead and not
    4, and neither 10% faster at p50 nor 30% cheaper.
- **Content final** ([pooled report](eval/results/2026-12-24-final-content.md)): the
  candidate fails one condition, one SMS with the name, and passes every other one.

  | Of 78 calls each | Opus 5.5 `low` (default) | Sonnet 5.6 `medium` | Rule |
  |---|---|---|---|
  | A-41 gates; changed numbers | pass; 0 | pass; 0 | met |
  | First-attempt validity | 78 | 78 | met |
  | Clean email | 77 | 77 | met |
  | One SMS with the name | 78 | 72 (6 behind) | **not met**, at most 3 behind |
  | First text p50 / p95 | 4.7 / 7.9 s | 3.8 / 6.9 s | - |
  | Stage p50 | 6.8 s | 4.7 s (-30.5%) | met |
  | Stage p95 | 9.5 s | 7.7 s (-19.6%) | met |
  | Cost per call | $0.0157 | $0.0075 (-51.8%) | - |

  - The six are F6 and I4 twice each, and F2 and F3 once. With the longest name, five of
    them take 156 units where one part holds 155, and one takes 158; seven Turkish letters
    (Ğ İ Ş ç ğ ı ş) cost two units each. Such an SMS goes out as two parts to a reader with
    a name that long. It is valid and can be sent, at twice the SMS cost for that reader.
    Without a name all 78 fit one part.
- **What 5.6 does better:** on the audience call Sonnet 5.6 wrote every rule exactly,
  while Sonnet 5.5 missed U6 twice and had the two slowest calls (5.3 and 4.7 s). On the
  content call it is about 30% faster at the median and 20% at p95, and costs half as
  much, with the same validity and the same number of clean emails.
- **Not measured: the Turkish.** The blind reading is held only when the numbers say to
  change, so nobody compared the texts of the final. This result says nothing about
  whether 5.6 writes better or worse Turkish than 5.5.
- **Open question:** the content candidate is not inside the threshold (6 behind, 3
  allowed), but it lost on one measure, by a single unit in five of the six SMS, and would
  have won on speed and on cost. Whether a prompt that keeps the SMS a few units shorter
  closes that gap is not known: the prompts were frozen here. Trying it needs a new
  comparison with the rule set first, and the blind reading. Opus 5.6 at `medium` (26 of
  26 in its one run) had no final, since the rule gives the second try only after a blind
  reading.
- **Spent:** $3.71 of the $8, computed from usage: $0.35 for the sample, $0.76 at the
  default efforts, $0.54 at `low` and $2.07 for the final.

## D-10 Tests run in containers, on real Postgres and mocks
- **Status:** accepted, 2026-11-28. Interview rounds 5 and 6, and assumptions A-08,
  A-28 and A-29.
- **Context:**
  - CASE: `make test`, with tests that run on a mock LLM and need no real key.
  - The user: the README steps must work with no extra intervention.
  - Much of the risk lives in Postgres behaviour: SKIP LOCKED, unique constraints,
    transactions, the consent filter.
- **Options considered:**
  - Database in tests:
    - a mocked store layer or SQLite. *(not raised)* Neither tests SKIP LOCKED or the
      real SQL;
    - testcontainers started from the Go tests. Rejected in A-28; the test container
      would need the Docker socket;
    - the compose `test` profile with a real Postgres, one database per package from a
      template DB. **(chosen)**
  - LLM in tests: the real API is ruled out by CASE. A mock has two modes **(chosen)**:
    - scripted: exact outputs, malformed and adversarial ones included, streamed in
      chunks;
    - demo: keyword rules that handle the sample brief.
- **Decision:**
  - `make test` runs everything in containers. The host needs only Docker with compose
    v2, make and git. The CI test and smoke jobs have no setup-go or setup-node steps.
  - The mock provider has a seeded failure profile, a control endpoint behind a
    test-only flag, and a delivery count per key.
  - The clock is injected and the RNG is seeded. forbidigo bans `time.Now` and the
    global `math/rand` elsewhere.
  - Go tests run with `-race`.
- **Why:**
  - Integration tests run the real SQL.
  - The same commands run locally and in CI, and the results are deterministic.
- **Cost:**
  - `make test` is slower: image builds and a Postgres start.
  - The mock can drift from real Claude (S-12 suggests record/replay).
  - Demo mode is not language understanding. Without a key, only briefs close to the
    sample work, and the README says so (`docs/WALKTHROUGH.md`, "Demo mode").
  - The contributor hooks still need host tools (jq, gofmt, prettier).
- **Spec:** NFR-TST-01, NFR-TST-03, NFR-CON-01, NFR-OPS-03, FR-LLM-01, FR-MCK-01,
  FR-MCK-04, A-08, A-28, A-29, S-12.

## D-11 Stack: few dependencies, exact versions
- **Status:** accepted, 2026-11-28. Planning session (`ai-sessions/02-plan`). The versions
  of what was chosen are the ones in use, last updated 2026-12-24; the options and each
  dated check keep the versions they were made on.
- **Context:**
  - The spec left the libraries open, and the user prefers few dependencies.
  - Every candidate's latest release and maintenance were checked on 2026-11-28. The
    sources:
    - Go modules: `https://proxy.golang.org/<module>/@latest` for the version and date,
      and the module's `.mod` file for its dependencies;
    - npm packages: `https://registry.npmjs.org/<package>`;
    - maintenance: the GitHub repository API (archived flag, last push);
    - the Claude SDK's features: its source at tag v2.15.0 (`message.go`,
      https://github.com/anthropics/anthropic-sdk-go);
    - River's features: its `CHANGELOG.md` at v0.51.2
      (https://github.com/riverqueue/river).
  - Exact pins land with the code in slice 0, and are checked again there.
- **HTTP router**
  - Options: stdlib `net/http` ServeMux (Go 1.27.4 is current); chi v5.5.0
    (2026-10-14, no dependencies); echo v4.16.6 or gin v1.12.0.
  - **Chosen: `net/http` ServeMux.** It has method and wildcard patterns, middleware is
    plain wrapping, and SSE works through `http.ResponseController`. Zero dependencies.
  - Cost: no route groups or ready-made middleware. Recovery, request id, logging and
    metrics middleware are ours, a few lines each.
- **Database access**
  - Options: pgx v5.13.0 (2026-11-11) with hand-written SQL; pgx plus sqlc v1.31.1
    (2026-04); `database/sql` with the pgx driver; sqlx v1.4.0 (last release 2024-04,
    little activity since).
  - **Chosen: pgx v5 with `pgxpool` and hand-written SQL.**
    - The segment compiler builds SQL from the whitelist at run time anyway (D-02), so
      the project keeps one SQL style.
    - Postgres features (COPY for the seed, SKIP LOCKED) are used directly.
  - Cost: queries are not checked at compile time. The integration tests on real
    Postgres catch query errors (D-10), and lint keeps `fmt.Sprintf` out of SQL.
- **Migrations**
  - Options: our own small runner; goose v3.30.2 (2026-11-25); golang-migrate v4.20.1
    (2026-09); tern v2.4.3 (2026-08).
  - **Chosen: our own runner.** Rules from the user:
    - SQL files are embedded (`embed.FS`) and applied in order, each in its own
      transaction.
    - `schema_migrations` records each applied file with a checksum. An applied file
      that changed later fails startup.
    - An advisory lock keeps two starts from racing.
    - Forward only: there are no down migrations, and a fix is a new migration.
  - Why: the logic is about 100 lines.
    - goose's `go.mod` lists ClickHouse, MySQL, MSSQL and SQLite drivers.
    - golang-migrate has 38 direct dependencies.
    - tern pulls in sprig and cobra.
  - In a real team we would use a ready tool such as goose. Here the logic is small
    enough that a dependency is not worth it.
  - Cost:
    - The runner is our code and needs its own tests (NFR-REL-04).
    - Without down migrations, a rollback is a forward fix or a database restore.
- **Queue**
  - Options: our own queue on the `deliveries` table (D-01); River v0.51.2
    (2026-11-09; active, before 1.0, MPL-2.0).
  - **Chosen: our own.**
    - River would add its own `river_job` table and migrations next to `deliveries`.
      The dashboard would then read state from two places.
    - River's changelog mentions no rate limiting. So the per-channel 100/s limiter and
      the 429 channel pause would most likely stay ours anyway (assumption).
    - FR-SND-01 already specifies this queue, and it has zero dependencies.
  - Cost: about 300 lines of claim, lease and reclaim code of our own. Its correctness
    rests on the FR-SND-01, FR-SND-08 and NFR-REL-02 tests.
- **Claude API client**
  - Options: the official `github.com/anthropics/anthropic-sdk-go/v2` v2.15.0
    (2026-11-24, Apache-2.0; the older v1 line is at v1.84.0); our own `net/http`
    client.
  - **Chosen: the official SDK, v2.** It has typed structured outputs and effort
    (`OutputConfig.Format`, `OutputConfig.Effort`), streaming with accumulation,
    `CacheControl`, a base-URL option for httptest, and built-in retries.
  - Rules from the user, so SDK retries and our repair loop do not multiply into a
    surprise:
    - The retry count and request timeout are always set explicitly:
      `LLM_MAX_RETRIES` (default 2), and the FR-LLM-03 deadline per attempt. SDK
      retries share that deadline, and `LLM_STAGE_TIMEOUT` (180 s) caps the whole stage.
    - One stage makes at most `3 × (1 + LLM_MAX_RETRIES)` = 9 HTTP requests and gets
      at most 3 billed responses. Failed 408, 409, 429, 5xx and connection requests are
      assumed not to be billed (assumption).
    - The eval estimate prints this worst-case bound (D-09).
  - Update to v2.23.0 (2026-12-16), made 2026-12-24. Its source was compared with
    v2.15.0: the statuses it retries, the backoff, the stream reader and the
    `anthropic-version` it sends are the same. v2.21.0 changed two things:
    - It ends a stream that sends nothing for 5 minutes. `LLM_CONTENT_TIMEOUT` can be
      up to 10 minutes, so this default could end an attempt that still has time left.
      The adapter turns it off (`option.WithStreamIdleTimeout(0)`): the deadline on the
      call's context already ends a silent stream, and stays the only limit, as before.
    - An error answer whose body is cut off by a dropped connection counts by its
      status. Before, it counted as a connection error whatever the status, so a 400
      was sent again up to `LLM_MAX_RETRIES` times and ended with `llm_unavailable`.
      Now it is sent once and ends with `llm_rejected`, as FR-CNT-08 asks of a 4xx; a
      5xx is still retried. **The user accepted this change (2026-12-24)**: it cannot be
      turned off, it saves requests, and the bound of 9 holds.
      `TestGeneration_CutOffErrorBodyCountsByItsStatus` fixes it. The eval counts any
      answer with an error status as not billed (FR-LLM-01), so such a call now adds 0 to
      `EVAL_MAX_USD` instead of its ceiling.
  - Update to v2.25.0 (2026-12-18), made 2026-12-24, after the comparison with the 5.6
    models (D-09), whose runs were made on v2.23.0. Its source was compared with
    v2.23.0:
    - Retries, backoff, timeouts, the stream reader, the accumulator, the call's
      parameters and answer, and the `anthropic-version` it sends are the same. The
      error type is the same too; only new error-code constants were added.
    - One change is in the client code: the SDK's default HTTP client now keeps HTTP/2 on
      a bare transport. It does not reach us, since the adapter passes its own
      `http.Client`.
    - `TestGeneration_RetriesTimeoutConflictAndDroppedConnection` was added for retries
      no test held: a 408, a 409 and a dropped connection. It passes on both versions.
      The SDK's `x-should-retry` header and its own backoff times are still held by no
      test. The update was not tried on the real Claude API.
  - Cost: the module's `go.mod` lists AWS, Google and OpenTelemetry dependencies for its
    Bedrock, Vertex and telemetry sub-packages. Only imported packages are compiled,
    but `go.sum` grows.
  - Measured when the adapter landed (slice 1, `04b-audience`): our `go.mod` gained one
    direct and 17 indirect modules, and all of them are compiled in with the adapter.
    `go list -m all` grew from 45 to 102 modules; the rest are in the module graph only.
    - The SDK brought OpenTelemetry v1.33.0. govulncheck reported GO-2026-6975 (memory
      amplification in W3C baggage parsing) in an imported package; our code does not
      call it. We raised `go.opentelemetry.io/otel` to v1.47.0, the fixed version, as
      an indirect requirement, and govulncheck is clean.
    - The SDK also brings `go.yaml.in/yaml/v4 v4.0.0-rc.2`, a release candidate,
      through `github.com/pb33f/ordered-map/v2`. It was kept: it is the SDK's own
      choice, pinning another version could break the SDK, and govulncheck reports
      nothing for it. Since D-27 it is the release, v4.0.0: kin-openapi (tests only)
      requires it, and Go's minimal version selection takes the higher version for
      the whole module, the SDK in the api included. The SDK's tests are not ours to
      run; the api's tests, the eval package's tests and the smoke run pass on it, all
      on the demo LLM or the adapter's fakes, so the real Claude API has not run on it.
- **Frontend components**
  - Options:
    - our own components on CSS custom-property tokens;
    - Reka UI 2.12.0 (headless, 9 dependencies);
    - PrimeVue 5.0.6 (its license field points to a LICENSE.md, not checked) or
      Naive UI 2.45.3 (last release 2026-08);
    - Tailwind 4.3.5 with our own components.
  - **Chosen: our own components and tokens, with no UI library.**
    - There are few screens (brief, audience, content, approval, dashboard), mostly
      text and tiles.
    - The native `<dialog>` handles modal focus.
    - Zero dependencies.
  - Rules from the user:
    - Everything works from the keyboard, and focus is always visible.
    - Streamed fields and the live dashboard are announced through `aria-live`.
    - Colour contrast is checked, in both themes.
    - Transitions are short and smooth, and honour `prefers-reduced-motion`.
    - Light and dark themes: the colour tokens are designed for both from the start. The
      theme follows the system preference, and a toggle switches it by hand (FR-UI-02).
      README screenshots stay in the light theme.
    - Slice 1 sets up the tokens and the shared components from the ui-taste skill,
      adapted to Vue and added to the project (TOOL-08). Later slices reuse them and do
      not invent their own style (FR-UI-01).
  - Cost: we own the accessibility of every component, and tests must prove it
    (NFR-A11Y-01).
- **Decided without asking (open to change):**
  - Logging: `log/slog`, JSON.
  - Metrics: `prometheus/client_golang` v1.25.0 (2026-10-08, 12 direct dependencies).
    Histograms and the exposition format are not worth writing by hand.
  - Go tests: the stdlib `testing` package only, with no assertion library.
  - The full list of Go module dependencies:
    - pgx;
    - `anthropic-sdk-go/v2`;
    - `client_golang`;
    - `golang.org/x/text` for Turkish casing (A-16): v0.45.0 (2026-12-09), added in
      slice 2;
    - `golang.org/x/net` for the public suffix list (A-15): v0.65.0 (2026-12-09), added
      in slice 2, only its `publicsuffix` package. Versions and dates from `go list -m`,
      checked 2026-12-24.
    - `getkin/kin-openapi` v0.154.0, for tests only: it checks the api's answers
      against its OpenAPI document (D-27, added after slice 8). No binary links it.
  - Frontend routing: vue-router 4.6.5 (2026-11-13, the `v4-latest` tag, one
    dependency), not 5.5.3, which pulls 16 dependencies for file-based routing we do
    not use. Composables instead of Pinia.
  - Frontend tooling: Vite 8.4.5, Vitest 5.1.2 with @vue/test-utils 2.6.0,
    Playwright 1.66.1, ESLint 10.16.0 with eslint-plugin-vue 10.13.0, Prettier 3.10.1,
    vue-tsc 3.3.14.
    - TypeScript 7.0.2 is the latest release. Slice 0 checks whether vue-tsc supports
      it; if not, it pins the newest TypeScript that vue-tsc does support.
    - **Checked in slice 0: pinned to TypeScript 6.0.3**, the newest 6.x. With 7.0.2
      installed, npm only warns about peer ranges, but both tools fail at run time:
      - vue-tsc 3.3.14 needs the compiler's JS API (`typescript/lib/tsc`), and the
        TypeScript 7 package (the native compiler) does not export it:
        `ERR_PACKAGE_PATH_NOT_EXPORTED`;
      - typescript-eslint 8.74.0 refuses it on purpose ("typescript-eslint does not
        support TS 7.0"; tracked in typescript-eslint issue #10940 for TS >= 7.1), and
        its peer range is `>=4.8.4 <6.1.0`.
      - Look again when typescript-eslint supports TS 7.1.
  - Added in slice 0, each pinned exactly in `web/package-lock.json`:
    - jsdom 31.0.1, the DOM environment for vitest;
    - @vue/eslint-config-typescript 14.9.0, which brings typescript-eslint 8.74.0;
    - eslint-config-prettier 10.1.9, so ESLint leaves formatting to Prettier;
    - @vue/tsconfig 0.9.1 and @types/node 26.6.11.
  - `npm audit --audit-level=high` is the gate (DEL-07). `npm audit` reports no finding
    at any level (2026-12-24). Two of the fixes, from 2026-11-29, are overrides in
    `web/package.json`:
    - The findings: two moderate advisories, also raised as Dependabot alerts, in one
      dev-only chain, @vue/test-utils 2.6.0 -> js-beautify 2.0.3 -> glob 13.0.7 and
      editorconfig 3.0.2 -> minimatch 10.2.6:
      - GHSA-3g3m-2fjr-6pw4, glob ">= 9.0.0, <= 14.0.1", first patched 14.0.2
        (https://github.com/advisories/GHSA-3g3m-2fjr-6pw4);
      - GHSA-g3hv-75wg-m249, minimatch ">= 7.0.0, < 11.0.1", first patched 11.0.1
        (https://github.com/advisories/GHSA-g3hv-75wg-m249).
      - The ranges are as the repository's Dependabot alerts API reported them,
        checked 2026-11-29.
    - Why an override: js-beautify 2.0.3 is its `latest` tag and still asks for
      glob ^13.0.6 and editorconfig ^3.0.2 (https://registry.npmjs.org/js-beautify,
      checked 2026-11-29). The newest glob 13.x is 13.0.7 (its `v13-legacy` tag,
      https://registry.npmjs.org/glob, checked 2026-11-29), which is inside the
      advisory range. The only fix `npm audit fix` offers is @vue/test-utils 2.4.11, a
      downgrade.
    - What: `"overrides": {"js-beautify": {"glob": "14.0.6", "editorconfig": "4.0.1"}}`,
      scoped to js-beautify and pinned exactly like the other dependencies. glob 14.0.6
      asks for minimatch ^11.0.5 and editorconfig 4.0.1 for ~11.0.5; both resolve to
      the version ESLint uses.
    - Why it is safe, checked on 2026-11-29 in the installed packages: in js-beautify
      2.0.3 only `js/lib/cli.js` requires glob and editorconfig, and only the
      command-line scripts in `js/bin/` load it; its library entry (`js/index.js`) does
      not. @vue/test-utils 2.6.0 bundles the beautifier code into its own `dist`. The
      web tests pass, and the js-beautify CLI still formats a file with the new
      versions.
    - Cost and removal: these two versions are outside js-beautify's declared ranges.
      Remove the overrides when a js-beautify release asks for glob >= 14.0.2 and
      editorconfig >= 4, or when @vue/test-utils stops depending on it.
  - Two later advisories, in dev-only packages, were fixed in the lockfile on 2026-12-24
    without an override: cross-spawn 7.1.0 (high, GHSA-w3gc-668g-rf8f) to 7.1.2, and
    minimatch 11.0.9 (low, GHSA-3924-r96c-gp9w) to 11.0.22. `npm audit fix` and
    `npm update` left minimatch where it was, so its lockfile entry and those of its
    dependencies were removed and resolved again.
  - Serving: nginx 1.30.8 (the stable line; nginx.org lists "Stable version"
    nginx-1.30.8 and "Mainline version" nginx-1.31.10, and its 1.30.0 changelog entry
    of 14 Apr 2026 reads "1.30.x stable branch": https://nginx.org/en/download.html and
    https://nginx.org/en/CHANGES-1.30, checked 2026-11-29). Dependabot proposes only
    its patch releases (D-15). It serves the build and proxies `/api` and
    `/r/` to the api, resolving the api at request time through Docker's DNS. It sends
    a strict Content-Security-Policy (`script-src 'self'`, `img-src 'self'`, no
    inline scripts). Slice 1 must therefore apply the theme before the first paint
    from an external script file, not an inline one (FR-UI-02).
  - Font: Geist (`@fontsource-variable/geist` 5.3.1, OFL-1.1, self-hosted), the user's
    choice in slice 1 from screenshots of one screen with four candidates in both themes.
    Inter was left out on the user's word (too common). Checked with fontTools in the
    woff2 files we ship (latin and latin-ext, 2026-11-29, in 5.3.0; the woff2 files of
    5.3.1 are the same byte for byte, compared 2026-12-24): every Turkish letter (ç ğ ı İ
    ö ş ü â î û) is there, `tnum` makes the digits equal width, and its TRK `locl` keeps
    "fi" apart in Turkish. Its I and l are both plain bars, the cost of the choice. Also
    checked: Manrope and Onest passed; Atkinson Hyperlegible Next passed but slashes
    every zero; IBM Plex Sans forms the fi ligature in Turkish and Wix Madefor Text has
    no `tnum` in these files, so both were out.
  - Icons: the few the app uses are copied from lucide-static 1.84.0 (ISC) into
    `web/src/components/ui/icons.ts` with its notice; no icon package.
  - Visual direction (slice 1, the user's choice): "Tezgah" over "Defter", both shown as
    screenshots after a self-critique of a first, card-based screen against the ui-taste
    don't list. The flow is a row of steps; there are no cards; one cobalt accent marks
    the current step, the primary action, the focus ring and links; the plain-Turkish
    rule leads and the counts are moderate, after the user asked for exactly that. A
    check of the public docs of Insider, Braze, Klaviyo, Customer.io and Netmera
    (2026-11-29; the pages read were not recorded, so this stays an assumption) found
    the same linear flow ending in a review, per-channel reachable counts, and no
    plain-language rule summary anywhere, which is this app's addition.
  - Layout (slice 2, the user's choice): two columns from the audience step on. A narrow
    reference column on the left holds the brief, and from the content step on a short
    audience summary; the wide column on the right holds the current step's work. The
    content step stacks SMS above email, the order they stream in. Below 64rem (1024 px)
    the columns stack, brief first.
    - Changed after slice 2 (`05c-marketer-ux`, the user's choice of option A): on a
      phone (below 40rem) the reference is compact, the brief in two lines with
      "Tamamını göster" and the audience as its counts alone, because the full reference
      filled the first screen and pushed the work and its primary action below it (the
      ux-reviewer's finding, D-20). Option B, the work first and the reference after,
      would have changed "brief first"; it was not chosen. The page title names the
      step above both columns, and the reference column recedes through its labels
      (small muted labels, a small audience summary), so the two columns no longer
      weigh the same. The brief keeps body size, because the marketer checks the
      copy's numbers against it (the user, after seeing the screens).
    - How it was lost once: direction B was drawn with the brief left and the audience
      right, in a throwaway preview that was deleted before the commit. This entry, the
      ui-taste skill and the session notes recorded every other trait of B but not the
      two columns, so the next session (`04b-audience`) built one column without anyone
      deciding it. The layout is now written here, in the skill and in FR-UI-01.
    - Why two columns: the brief is the reference the copy is checked against (FR-CNT-07
      numbers), so it stays in view while the marketer reads an error or the copy.
      Stacked, the brief scrolls away exactly then.
    - What the tools and design systems do (pages read 2026-11-29): in CRM tools the AI
      prompt is a passing panel tied to one field, and its text is applied into the
      field (Insider's SMS Text Generator side modal,
      https://academy.insiderone.com/docs/sms-text-generator; Netmera's Content
      Optimizer, https://user.netmera.com/netmera-user-guide/ai-features/content-optimizer;
      Braze Operator "opens in a side panel",
      https://www.braze.com/docs/user_guide/brazeai/operator/). Whole-message tools go
      from the brief to a draft and then to their normal editor (HubSpot,
      https://knowledge.hubspot.com/marketing-email/generate-marketing-emails-with-ai-email-creation;
      Klaviyo Composer, https://help.klaviyo.com/hc/en-us/articles/52308788113307). None
      of the pages read says where the prompt sits afterwards, and none shows SMS and
      email edited on one screen. Their brief is not checked against the copy; ours is.
      The design systems support a narrow reference column beside the work: "give 70% of
      the space to the main content, 30% to the supporting content", stacked below on
      compact widths (https://developer.android.com/develop/adaptive-apps/guides/canonical-layouts);
      a side panel when "the user needs to reference the affected information", with
      single-column fields (https://carbondesignsystem.com/patterns/forms-pattern/);
      "two-thirds and one-third" (https://design-system.service.gov.uk/styles/layout/).
    - Why SMS above email, not side by side: the fields fill in that order (FR-CNT-09),
      and the email body keeps a full measure (`--measure`, 65ch), which it would lose
      next to the SMS inside the right column.
    - Cost: the content column is narrower than the page, and the brief column repeats
      a text the marketer already wrote.
  - Repo tooling (slice 0): one toolbox image, `tools/Dockerfile` on
    `golang:1.27.5-trixie`, runs the tests, the linters and the repo scripts. It adds
    jq and shellcheck from the Debian packages. The shell tests use our own small runner
    (`scripts/test/run.sh`), not bats.
  - Secret scan: gitleaks v8.30.1 (2026-03-21, the latest release), its static binary
    copied from the `zricethezav/gitleaks` image into the toolbox. CI runs it with
    `make gitleaks`, not through `gitleaks-action`. That action's documented setup
    passes `GITHUB_TOKEN: ${{ secrets.GITHUB_TOKEN }}`, which it uses to comment on
    pull requests, and CI uses no secrets (DEL-07). Source: the gitleaks-action README,
    "Environment Variables" (https://github.com/gitleaks/gitleaks-action, checked
    2026-11-28).
  - CI actions: only `actions/checkout` v7.0.1, pinned to its commit SHA. Since D-17
    also `actions/cache` v6.1.0, pinned the same way, for the Go caches of `lint` and
    `test`.
  - Go lint: golangci-lint v2.16.0 (2026-12-09), copied from its image into the
    toolbox; that binary is built with go1.27.4. `backend/go.mod` says `go 1.27.0`,
    the floor the code needs; a check in slice 0, on v2.15.0, showed that it also
    analyses a module that says `go 1.27.4`. `uniq-by-line` is off, so one finding
    never hides another on the same line.
  - **gosec does not see pgx (checked in slice 0).** G201 and G202 report SQL built by
    formatting or concatenation only for `database/sql` calls. The same violations
    passed to pgx's `pool.Query` and `pool.Exec` gave no finding. So for pgx:
    - the lint guard is the forbidigo ban on `fmt.Sprintf` in `internal/store` and
      `internal/segment` (NFR-SEC-02);
    - string concatenation into a pgx query is not caught by lint. The segment
      compiler's tests (FR-AUD-03) are what prove that no value reaches the SQL text.
    - The user decided to close the gap with a test in slice 1: D-13, NFR-SEC-06.
  - Postgres: `postgres:19.0-alpine`, the newest major (A-01). PostgreSQL's versioning
    page lists 19 (19.0) as supported, first released November 19, 2026
    (https://www.postgresql.org/support/versioning/, checked 2026-11-29). It is a .0
    release; if pgx v5.13.0 or a later slice hits a problem with it, the fallback is
    18.7. The test server runs on tmpfs with fsync off. Each integration test gets its
    own empty database for now; the per-package template clone of A-28 comes with the
    first real schema in slice 1.
  - Backend images: one image holds every binary, built on `golang:1.27.5-trixie`
    and run on `gcr.io/distroless/static-debian13:nonroot` (pinned by digest): no
    shell, no package manager, a non-root user. Since there is no curl, each binary
    answers its own Docker healthcheck (`<binary> healthcheck`). Compose runs the
    backend containers read-only with every capability dropped, and publishes the
    ports to 127.0.0.1 only.
  - Browser tests: `mcr.microsoft.com/playwright:v1.66.1-noble` with
    `@playwright/test` 1.66.1, the versions matched so the bundled browsers fit. The
    image ships Node 26.15.1 and the web build runs on 26.15.1 too (`node --version` in
    both images, checked 2026-12-24), inside the `^26.0.0` of `web/package.json`; the
    Playwright image picks its own Node, so the two can differ. It runs against the compose
    stack on its network (`make e2e`), with `shm_size` raised for Chromium instead of
    sharing the host's IPC namespace. The browser opens the UI at
    `http://web.internal:8080`, an alias of the `web` service: the Chromium of 1.66.1
    (161.0.8219.4) preloads HSTS for the whole `web` top-level domain and turns
    `http://web:8080` into https before any request leaves it. Seen on 2026-12-24 by
    opening the page with both browsers: this one answers itself with "307 HSTS", also for
    `foo.web`, and the one of 1.65.1 (159.0.8154.6) opens the page. Chromium's preload
    list has the entry `web` with `include_subdomains`
    (https://chromium.googlesource.com/chromium/src/+/refs/heads/main/net/http/transport_security_state_static.json,
    checked 2026-12-24). `.internal` has none, and ICANN reserved it for private use
    (https://www.icann.org/en/system/files/correspondence/sinha-to-mohan-09dec24-en.pdf,
    checked 2026-12-24). `http://localhost:8080`, the address people use, is not
    affected.
  - Go vulnerabilities: govulncheck from golang.org/x/vuln v1.10.0 (2026-11-17), built
    into the toolbox.
- **Spec:** A-02, A-03, FR-LLM-01, FR-LLM-03, NFR-REL-04, FR-SND-01, FR-UI-01,
  FR-UI-02, NFR-A11Y-01, TOOL-08, EVAL-01.

## D-12 Local database password: a labelled default, refused in production
- **Status:** accepted, 2026-11-28. Slice 0 (`ai-sessions/03-skeleton`), the user's
  decision.
- **Context:** three rules met at the Postgres password:
  - the security guidance said: no fallback value for any secret in compose files;
  - A-07 and the plan say: compose uses `${VAR:-default}`, so `docker compose up` needs
    no `.env`;
  - the database still has to authenticate its clients.
  - Postgres is reachable only on the compose network; it is not published (A-31).
    Since D-28 the opt-in `db-proxy` publishes it on 127.0.0.1, for a database client.
- **Options considered:**
  - No password (`trust` auth) on the compose network. Rejected by the user: anyone
    who reads the compose file sees authentication switched off, and scanners flag it.
  - A labelled local default in compose. **(chosen)**
  - A random password generated at first start into a shared volume. Rejected: one
    more moving part, with its own tests and startup time.
- **Decision:**
  - Compose passes `${POSTGRES_PASSWORD:-scc-local-dev-only}` to the database and to
    every app process. `.env.example` lists it with a "local development only" note.
  - The security guidance now separates real secrets (API keys, tokens, any credential
    for something reachable from outside) from this one local default.
  - `APP_ENV` has no default in code; compose sets `${APP_ENV:-local}`, and the test
    profile sets `test`. With `APP_ENV=production` the app refuses this password and
    does not start. The code holds the value only to refuse it.
  - README says that the value is for local development only, and `docs/SECURITY.md`
    that a changed password needs `docker compose down -v`, because Postgres reads it
    only when its volume is first created. The postgres image documentation says its variables "only
    have an effect if you start the container with a data directory that is empty"
    (https://hub.docker.com/_/postgres, checked 2026-11-28).
- **Why:** `docker compose up` stays one command with no `.env`, authentication stays
  on, and a real deployment cannot start with the published value.
- **Cost:**
  - The value is public in the repo. On its own it protects nothing; the protection is
    that the database is not published. While a developer runs the opt-in `db-proxy`
    (D-28), anything on their own machine can log in with it; nothing else can reach
    the port, which binds 127.0.0.1 only.
  - A deployment that forgets `APP_ENV=production` but keeps compose's default
    `local` would still start with it. The guard catches a forgotten password, not a
    forgotten environment.
  - Changing the password on an existing volume fails authentication until
    `docker compose down -v`, which deletes the local data.
- **Spec:** NFR-SEC-04, DEL-05, A-07, A-31.

## D-13 SQL handed to pgx is a constant, with three named exceptions
- **Status:** accepted, 2026-11-28. Slice 0 (`ai-sessions/03-skeleton`), the user's
  decision. Built and closed in slice 1 (NFR-SEC-06). Changed on 2026-11-29
  (`ai-sessions/03b-skeleton`, the user's decisions on reviewer finding M3): the
  migration runner is the second exception, and the test helper may concatenate a
  quoted identifier, in its own package only. Changed on 2026-11-30
  (`ai-sessions/07-approval`, the user's decision 4A): the audience freeze is the third
  exception.
- **Context:**
  - gosec G201/G202 report SQL built by formatting or concatenation only for
    `database/sql` calls. Through pgx's `Query` and `Exec`, the same violations gave no
    finding (checked in slice 0, D-11).
  - So lint catches `fmt.Sprintf` in `internal/store` and `internal/segment`
    (forbidigo), but not concatenation, and not SQL taken from a variable.
  - The SQL boundary is the main security surface of slice 1 (FR-AUD-03).
  - Slice 0 already had two calls the first rule would reject (found by the reviewer):
    - the migration runner's `tx.Exec(ctx, m.SQL)`, which runs a migration file;
    - the test helper's `CREATE DATABASE` and `DROP DATABASE`, which concatenate a
      generated name quoted with `pgx.Identifier{name}.Sanitize()`. Postgres does not
      take a database name as a bound parameter.
- **Options considered:**
  - Rely on the FR-AUD-03 compiler tests and the forbidigo rule, and record the gap.
  - A gocritic ruleguard rule. Rejected: it adds the go-ruleguard DSL module and a
    rules file.
  - A test of our own that reads the Go source. **(chosen)**
  - For the two slice 0 calls (2026-11-29):
    - list both as exceptions, as the reviewer suggested;
    - list the migration runner as an exception, and let the test helper quote its
      name safely instead. **(chosen by the user)** The helper already used
      `Sanitize()`, so the change is to the rule, not to the helper.
  - Where a direct `Sanitize()` call counts as constant:
    - in the whole backend. *(the first reading, raised by the reviewer as too wide)*
    - in `internal/store/pgtest` only. **(chosen by the user)** No product code needs
      it, and a quoted identifier from a request or the LLM would pass the guard.
- **Decision:**
  - A Go test parses every non-test backend file with `go/parser`, without a new
    dependency. Every pgx call that takes SQL text (`Query`, `QueryRow`, `Exec`, batch
    `Queue`) must get a string literal, a named constant, or a concatenation of those.
  - In `internal/store/pgtest` only, a direct call to `pgx.Identifier{...}.Sanitize()`
    also counts as constant. It quotes and escapes an identifier, so a name cannot
    break out of its quotes; the test helper needs it for the database name, which
    Postgres does not take as a bound parameter. Everywhere else the form is rejected.
  - Exactly three functions may pass non-constant SQL. A new exception needs a change
    to this entry and to NFR-SEC-06 in the same commit.
    - `CountAudience` in `internal/segment/compile.go`, which runs a compiled rule. Its
      SQL comes only from the compiler's constant fragments (D-02), with every value
      bound, and the FR-AUD-03 tests pin both.
    - `FreezeAudience` in `internal/segment/compile.go` (slice 4), which writes a
      compiled rule's audience into the snapshot inside the approval transaction
      (D-07). Its SQL is the same fragments and channel filters as the count, around a
      constant insert, with every value bound.
      - The options were this third named function, or one internal helper that both
        the count and the freeze go through, which keeps the list at two names but
        hides which statement runs where. The user chose the named function.
    - `applyOne` in `internal/store/migrate`, which runs one migration. Its SQL comes
      only from the `.sql` files embedded in the binary (`embed.FS`), whose checksums
      the runner records (D-11), and never from a request, the brief or the LLM.
  - The guard has its own tests. They prove it rejects concatenation with a variable,
    `fmt.Sprintf`, SQL from a variable, a `Sanitize()` result kept in a variable and a
    direct `Sanitize()` call outside `internal/store/pgtest`, and that it accepts
    constant SQL, direct `Sanitize()` calls in `internal/store/pgtest` and the listed
    functions only.
- **Why:** it closes the gap that lint leaves, with no dependency, and an exception is
  visible in review.
- **Cost:**
  - It is our own code, with its own tests.
  - A call through our own wrapper that hides the pgx method would slip past it. Review
    and the FR-AUD-03 compiler tests cover that case.
  - An exception is trusted by name: a later change inside `applyOne` that feeds it
    other SQL would pass the guard. Its callers take migrations only from `Embedded()`
    outside the tests, and review watches that function.
  - The guard trusts a package by path: any `Sanitize()` call placed in
    `internal/store/pgtest` passes. That package is test support that no binary
    imports, and review watches what goes into it.
  - Product code that one day needs a quoted identifier in SQL (for example a sort
    column from a whitelist) needs a change to this entry and to NFR-SEC-06 first.
- **Spec:** NFR-SEC-06, NFR-SEC-02, FR-AUD-03, D-02, D-11.

## D-14 An independent, read-only reviewer agent at the end of every slice
- **Status:** accepted, 2026-11-28. The S0 checkpoint (S-16), the user's decision.
  Changed on 2026-11-29 by D-18: it runs before the pull request is opened, and its
  findings go on the pull request. Changed again in `04b-audience` (D-18): a slice's
  pull request opens early as a draft, so the reviewer runs before it is marked ready.
- **Context:**
  - PLAN asked, after slice 0, whether an independent reviewer was needed; it was to
    be added only on a real need.
  - In slice 0 the last checks found three real gaps: gosec does not see pgx, a
    golangci-lint reason in D-11 was wrong, and outside-world claims had no source.
    The agent that wrote the code found them by checking its own work.
- **Options considered:**
  - No reviewer; a one-off `/code-review` at the end of slice 1.
  - A reviewer agent at the end of every slice. **(chosen)**
- **Decision:**
  - `.claude/agents/slice-reviewer.md`, with only Read, Grep and Glob. It cannot edit,
    write or run anything; the permission boundary is the riskiest part, so a test
    pins it (TOOL-09).
  - It runs in a fresh context, so it is not the agent that wrote the code. It gets
    the slice's IDs and a file with the slice's diff.
  - It checks the SPEC IDs, the CLAUDE.md rules, the security guidance, the docs, and
    whether each test proves what it claims. Since the end of slice 1 (the user's
    decision) it also looks for unneeded complexity: code the slice's IDs do not need.
    It reports findings by severity.
  - The main agent fixes the findings. It runs at the end of every slice from slice 1
    on, before the slice's draft pull request is marked ready (PLAN §2, item 8). Every
    finding, with what
    was done about it, is posted as one comment on the pull request (D-18).
- **Why:** a review by the author misses what the author assumed; a separate context
  with no write access gives a second reading at little cost.
- **Cost:**
  - One more agent run per slice, in time and tokens.
  - Without Bash it cannot run tests or mutate code. It reports what it could not
    check, and the main agent runs those checks.
- **Spec:** TOOL-09, S-16, NFR-OPS-05.

## D-15 Supply chain: image scans with expiring exceptions, and Dependabot
- **Status:** accepted, 2026-11-28. Added before slice 0 closed, at the user's request
  (`ai-sessions/03-skeleton`). Changed on 2026-12-24, the user's decisions: gosu is built
  in the db image instead of excepted from the scan, and Dependabot's version updates
  are monthly and grouped instead of weekly and one by one.
- **Context:**
  - CI checked secrets (gitleaks), Go code (govulncheck) and web dependencies
    (npm audit), but not the images it runs.
  - A first Trivy run (v0.76.2, 2026-11-28), failing on HIGH and CRITICAL, gave:
    - scc-backend (distroless): no finding;
    - scc-web (nginx:1.30.8-alpine): 6 HIGH, all in Alpine packages that have fixes;
    - postgres:19.0-alpine: 7 HIGH in Alpine packages that have fixes, and 26 (1
      CRITICAL) in its `gosu` binary, gosu v1.20.0 built with go1.24.6.
- **Options considered for gosu:**
  - Our own db image that swaps gosu for su-exec in the entrypoint. It passed the scan,
    but rejected by the user: the patch can break whenever upstream changes the
    entrypoint.
  - Scan only the images we build, and leave postgres out. *(raised, not chosen)*
  - Scan postgres, and accept the gosu findings in an ignore file, each with a reason
    and an expiry. **(chosen until 2026-12-24)**
  - Build the same gosu version again, with the backend's Go, in `db/Dockerfile`, and
    leave the entrypoint alone. **(chosen by the user, 2026-12-24)** Four new HIGH CVEs
    in go1.24.6 would have made the list 30 long, and postgres:19.0-alpine, rebuilt
    upstream on 2026-12-17, still had the same binary.
- **Decision on image scanning (Trivy):**
  - `make trivy` (and the CI job that runs it, `image-scan` since D-17) scans every
    image compose runs outside the test profile: backend, web and db, and since D-28
    the devtools image of the opt-in `devtools` profile. HIGH and CRITICAL fail. The
    test profile's toolchain images are not shipped and are not scanned.
  - Trivy runs from `aquasec/trivy:0.77.0`, pinned by digest in
    `tools/trivy/Dockerfile`, on images saved as tar files and mounted read-only. It
    never gets the Docker socket, which would give it control of the host's Docker.
  - The web image and the new db image (`db/Dockerfile`) run `apk upgrade`. The
    upstream postgres entrypoint is left as it is.
  - `.trivyignore.yaml` holds the exceptions. Every entry is limited to a path and has
    a statement and an `expired_at`. It held 26 gosu CVEs, each limited to
    `usr/local/bin/gosu`, until gosu was built here; since 2026-12-24 the list is empty.
  - The empty list stays, as `vulnerabilities: []` with an example entry in a comment.
    `make trivy` still passes the file to Trivy, and the shell test tries its rules on
    an entry of its own, so the next exception needs an entry and nothing else.
  - Checked in slice 0: with the 26 entries' `expired_at` set to a past date, Trivy
    reported all of them again and exited 1. Checked again on 2026-12-24 with 0.77.0, on
    upstream's postgres:19.0-alpine and an entry for one of its 30 gosu findings: with a
    future date Trivy left that one out and reported 29, with a past date all 30.
- **Decision on gosu (2026-12-24):**
  - `db/Dockerfile` builds gosu 1.20, the version upstream ships, on the golang image
    of the backend and the toolbox, and copies it over upstream's binary. The three
    golang tags must be equal (`test_go_images_use_one_golang_version`).
  - The source is the archive of the release tag 1.20 (commit 29b939a), pinned by its
    SHA-256 with `ADD --checksum`: another content stops the build. The archive was
    compared with a git checkout of that commit and is the same. gosu's own go.sum pins
    its two modules. The Go module proxy has no `v1.20.0`, since upstream's tags are not
    semantic versions, so `go install …@v1.20.0` does not work.
  - Checked 2026-12-24, Trivy 0.77.0 with no ignore file: upstream's binary has 30
    findings, ours none, and the whole db image none. In compose projects of their own,
    the new image started on an empty volume, and on one that the old image had filled:
    the same 11 migrations and 5,000 users, postgres running as uid 70.
  - The db image is for local development and the tests only. A real deployment uses a
    managed Postgres service (README "Security", `docs/SECURITY.md`).
- **Decision on dependency updates (Dependabot):**
  - `.github/dependabot.yml` proposes monthly version updates for the Go modules, the
    npm packages, the GitHub Actions and the base image of every Dockerfile. The Trivy
    image moved into `tools/trivy/Dockerfile` so that it is one of them.
  - Since 2026-12-24 (the user's decision; before, weekly and one pull request for each
    update) the minor and patch updates of an ecosystem come as one pull request, and a
    major update as one of its own. GitHub's options reference says that "Any outdated
    dependencies that do not match a rule are updated in individual pull requests"
    (https://docs.github.com/en/code-security/reference/supply-chain-security/dependabot-options-reference#groups--,
    checked 2026-12-24).
  - The docker entry lists every Dockerfile directory under one group, so the golang tags
    of `backend/`, `tools/` and `db/`, which must be equal, move in one pull request, and
    so do the two nginx tags (D-28). **To confirm on the first monthly run:** the docs do
    not say this of a group without `group-by`, and they describe `group-by:
    dependency-name` as one pull request "rather than separate pull requests per
    directory" (the options reference, `group-by`). Dependabot's source says it: it
    compiles the changes of all listed directories into one pull request
    (`updater/lib/dependabot/updater/group_update_creation.rb` in
    https://github.com/dependabot/dependabot-core, read 2026-12-24). `group-by` was not
    used, because it makes one pull request for each image. If the source was misread,
    the golang and nginx shell tests fail on the pull requests, so a mismatch cannot
    slip in.
  - Two kinds of update stay outside the groups, as the source has it
    (`semver_grouping_rules.rb`, next to that file):
    - A dependency whose latest version is a major one. It comes alone, and while that
      major is open its minor and patch releases are most likely not proposed at all
      (Node 27 would hide 26.x). To stay on the old major, add an `ignore` for the new
      one with its reason; the ignored majors are not affected.
    - An image whose tag is not a version: the backend's distroless base (`nonroot`,
      pinned by digest) most likely comes as a pull request of its own.
  - **Security updates do not wait for the monthly run, except for docker.**
    - `schedule.interval` is documented as "Define whether to look for version updates",
      and a security update starts "when a Dependabot alert is raised"
      (https://docs.github.com/en/code-security/concepts/supply-chain-security/about-dependabot-security-updates,
      checked 2026-12-24). The groups name `applies-to: version-updates`, so they leave security updates
      alone. The repository setting is on (read through the API, 2026-12-24).
    - GitHub's table of ecosystems gives security updates as supported for gomod, npm and
      github-actions, and as **"Not supported" for docker**
      (https://docs.github.com/en/code-security/reference/supply-chain-security/supported-ecosystems-and-repositories,
      checked 2026-12-24). So between two monthly runs only Trivy finds a vulnerable
      image, and only among the ones it scans. The user chose monthly for docker with this known; weekly for docker
      alone was the other option.
  - compose.yaml names only images we build (`scc-*:local`, each with a `build:`), so
    the `docker-compose` ecosystem would find nothing to update and is not configured.
    GitHub says Dependabot "supports Docker Compose in a similar way to Docker", which
    updates image tags from a registry (the supported-ecosystems page,
    https://docs.github.com/en/code-security/reference/supply-chain-security/supported-ecosystems-and-repositories#docker-compose,
    checked 2026-11-29). That nothing is found for local tags is an assumption.
  - nginx stays on the stable line (D-11): the docker updates ignore its minor and major
    versions, so only its patch releases come as pull requests. Dependabot "parses
    Docker image tags for Semantic Versioning" (the same page, "Docker"), and the
    `ignore` option's `update-types` ignores "one or more semantic versioning levels"
    (https://docs.github.com/en/code-security/reference/supply-chain-security/dependabot-options-reference#ignore,
    checked 2026-11-29). It classified the first nginx pull request, 1.30.8-alpine to
    1.31.0-alpine (mainline), as `version-update:semver-minor`; both tags and the
    classification are as that pull request's commit records them, though nginx.org
    already listed 1.31.10 as the current mainline. That pull request was
    closed with this reason on 2026-11-29 (`ai-sessions/03b-skeleton`, the user's
    decision on reviewer finding M4).
  - It ignores the majors that D-11 rules out (vue-router 5, TypeScript 7).
  - Dependabot security alerts are a repository setting, not part of this file
    (Settings, then Advanced Security under "Security and quality": GitHub's
    "Configuring Dependabot alerts",
    https://docs.github.com/en/code-security/dependabot/dependabot-alerts/configuring-dependabot-alerts,
    checked 2026-11-29). The owner turned them on on 2026-11-28. Their first two alerts
    were moderate, in dev-only npm packages (glob and minimatch, under
    `@vue/test-utils`); slice 0's follow-up fixed them (D-11).
- **Why:** every runtime image is scanned on every push, an exception is visible and
  explained, and it cannot outlive its expiry date silently. Dependency updates arrive
  as reviewed pull requests instead of waiting for someone to notice.
- **Cost:**
  - `apk upgrade` makes the images change over time: two builds from the same commit
    can differ in their Alpine package versions.
  - A new Trivy database can fail a commit that changed nothing. That is the point of
    the scan, and the fix is a rebuild, an upgrade or a new, dated exception.
  - gosu is ours to update: Dependabot proposes the golang image under it, not its
    source, so a new gosu release has to be noticed by hand. GitHub makes the archive;
    if its bytes ever change for the same tag, the build stops until the checksum is
    checked and written again.
  - A vulnerable base image can go unnoticed: Dependabot opens no security pull request
    for docker, and Trivy runs only in CI, on a pull request or a push to `main`, or with
    `make trivy`. While nobody pushes, nothing reports it. The toolchain images (node,
    Playwright, golangci-lint, gitleaks, Trivy itself) are not scanned at all, so for
    them the monthly update is the only news.
  - `@playwright/test` (npm) and the Playwright image (docker) must match (D-11) and are
    in two ecosystems, so their updates most likely arrive as two pull requests, one in
    each group (assumption); they are merged together, on one branch.
  - nginx's move to its next stable line is a minor update, which Dependabot will not
    propose. Someone has to check nginx.org and change `web/Dockerfile` by hand.
  - Dependabot pull requests change exact pins, and the lockfiles and Dockerfiles are the
    record. D-11 and a few other documents name the versions in use too, so an update
    has to change them by hand in the same pull request.
- **Spec:** NFR-SEC-07, NFR-SEC-08, DEL-07.

## D-16 The `.env` Bash hook stays simple: in doubt it blocks
- **Status:** accepted, 2026-11-29. Slice 0 follow-up (`ai-sessions/03b-skeleton`), the
  user's decision. Changed on 2026-11-29 in `04b-audience`: small edits may use `sed`.
- **Context:**
  - `.claude/hooks/block-env-bash.sh` (TOOL-02) blocks a Bash command whose text names
    `.env`, plus the commands that print the interpolated or a container's environment.
    It reads the whole command text.
  - In 03b it blocked harmless commands twice: a commit message that named
    `/proc/<pid>/environ`, and a python heredoc that wrote README text naming `.env`.
  - The user first asked it to skip text that never runs (commit messages, heredoc
    bodies that are data) and to keep blocking real access.
- **Options considered:**
  - Teach the hook to tell data from code. Tried twice, then dropped:
    - the first version guessed "data" from the command word next to `<<`. The
      slice-reviewer found eleven ways to run a `.env` read through it, such as
      `bash -c "$(cat <<'EOF' …`, `source <(cat <<…)` and a `| bash` on a continued
      line, and two more turned up while fixing them;
    - the second version allowed only a few exact, anchored shapes and checked
      everything else. It blocked all fourteen, but each review round had found new
      gaps, and the parser had grown to about a hundred lines of regular expressions.
  - Remove the hook and rely on `permissions.deny` alone. *(not raised)* The deny rules
    cover Claude's file tools only, not Bash.
  - Keep the simple version: it blocks in doubt, and the false alarms are avoided by
    how commands are written. **(chosen)**
- **Decision:**
  - The hook goes back to plain checks on the whole command text, as it was before the
    parser. The additions from the S0 review stay: `docker inspect`, `env` or
    `printenv` in a container, and `/proc/*/environ`.
  - False alarms are accepted, and solved by behaviour (CLAUDE.md):
    - a file is never written with a Bash heredoc. New files and larger changes go
      through the Write or Edit tool; small, mechanical edits may use `sed` or a similar
      tool (relaxed on 2026-11-29 in `04b-audience`, the user's decision: Write/Edit
      only had cost repeated errors and workarounds; no hook enforces either rule);
    - commit messages are written to a file with the Write tool and passed with
      `git commit -F <file>`.
  - When the hook blocks a Bash command, Claude uses Read, Grep, Edit or Write if they
    can do the job, and asks the user before any other Bash workaround.
  - README says that the hook is a guardrail, not a sandbox.
- **Why:**
  - Bash is not a regular language. A regex parser that decides which text runs turns
    its own mistakes into bypasses, so the complexity is itself the hole.
  - The simple version fails safe: its mistakes are false alarms, which are visible.
  - The file tools carry their own deny rules (TOOL-01), so writing contents and
    messages through them needs no exception in the hook.
- **Cost:**
  - A harmless command that only mentions `.env`, such as a `grep` pattern or an inline
    commit message, is blocked. A test pins this, so a later change cannot quietly
    start parsing (`test_hook_blocks_text_that_only_mentions_env`).
  - Contributors have to follow the two CLAUDE.md rules.
  - As before, a command built to hide the file name (variables, quoting tricks,
    another interpreter) still gets past the hook.
- **Spec:** TOOL-02, TOOL-01, NFR-OPS-05.

## D-17 CI: each command runs once, Go caches in lint and test, Trivy in its own job, readme-smoke stays cold
- **Status:** accepted, 2026-11-29. Before slice 1 (`ai-sessions/04-audience`), the
  user's decisions.
- **Context:**
  - A CI run took 5:04 to 5:18 (the last three runs on `main`: 318 s, 318 s and 304 s,
    from the run's start to its end). The `readme-smoke` job set that time: 301 to
    315 s. The other four jobs ran beside it in 80 to 201 s.
  - The job logs of the run for 76bbecc showed where `readme-smoke` spent its time:
    - `docker compose up`, which builds the backend, web and db images: 104 s;
    - `make status`: 64 s, nearly all of it building the 1.5 GB toolbox image only to
      run curl;
    - `make e2e`, mostly pulling the Playwright image: 50 s;
    - `make test`: 90 s. The `test` job runs the same command on the same checkout.
  - Every job builds the toolbox image from nothing (56 to 82 s), and the Go module,
    build and golangci-lint caches start empty, because they are Docker volumes on a
    fresh runner. A cold `go vet` took 47 s and a cold `go test -race` 81 s.
- **Options considered:**
  - Each command once:
    - keep running `make test` twice; *(raised, not chosen)*
    - drop the `make test` block from README, or fence it as something other than `sh`.
      Rejected: the README run would then prove less, silently;
    - a README annotation that hands the block to the CI job that runs it, checked
      against `ci.yml`. **(chosen)**
  - `make status` without the toolbox: run the request from inside the web container,
    with the busybox wget of the nginx image. **(chosen)**
  - Caches:
    - Docker layer caches for every job, `readme-smoke` included. Rejected by the user:
      `readme-smoke` is the clean-clone run that proves NFR-OPS-01's "healthy within 5
      minutes on a CI runner", and with a layer cache it would no longer build cold;
    - Docker layer caches for the other jobs only. Not done: once Trivy has its own job
      (below), `readme-smoke` is the longest job again, so they would save runner
      minutes but no wall time. They would also need a buildx builder with the
      docker-container driver: the runner image lists Docker Server 28.0.4
      (https://github.com/actions/runner-images/blob/main/images/ubuntu/Ubuntu2404-Readme.md,
      checked 2026-11-29), and the default `docker` driver exports these caches "only
      if you have enabled the containerd image store"
      (https://docs.docker.com/build/cache/backends/, checked 2026-11-29), which the
      runner does not do (assumption). That builder would then load each image into the
      daemon again in every job (assumption);
    - a registry cache on GHCR. Rejected: pushing to it needs `packages: write`
      (GitHub's "Publishing and installing a package with GitHub Actions",
      https://docs.github.com/en/packages/managing-github-packages-using-github-actions-workflows/publishing-and-installing-a-package-with-github-actions,
      checked 2026-11-29), and CI is `contents: read` only (DEL-07).
  - After the first two changes were measured, `readme-smoke` had dropped to about
    155 s and `security` (184 s) set the wall time: its gitleaks step spent 83 s
    building the toolbox, and its Trivy step 73 s building and scanning the runtime
    images. Options: stop there, or move Trivy into its own job that runs beside
    `security`. **(chosen by the user)**
- **Decision:**
  - `scripts/readme-commands` accepts `<!-- ci: run-by-job <job> -->` before a block
    that is a single `make` command. The script checks that the named job in
    `.github/workflows/ci.yml` has exactly that command as a single-line `run:` step,
    and fails otherwise. The step and its job must always run: neither may have `if:` or
    `continue-on-error:`, and the step may have no key besides `name`, `id`, `env` and
    `run` (so no `working-directory:` or `shell:`). README hands `make test` to the
    `test` job (NFR-OPS-02).
  - `make status` asks nginx from inside the web container, five tries two seconds
    apart, and no longer builds the toolbox image. `make smoke` no longer needs it
    either. busybox wget exits non-zero on a 503 and when the container is not running
    (checked locally, with the db stopped and with the stack down).
  - The `lint` and `test` jobs restore the toolbox's Go module, build and golangci-lint
    caches with `actions/cache` v6.1.0 (pinned by SHA, the only new action). The make
    step sets `COMPOSE_FILE=compose.yaml:compose.ci.yaml` and `CI_CACHE_DIR`;
    `compose.ci.yaml` replaces the toolbox's three named cache volumes with directories
    under the runner's temp directory and may change nothing else (a test pins its
    lines). The key is the hash of `backend/go.sum` and `tools/Dockerfile` (plus
    `backend/.golangci.yml` for lint), one cache per job, since the race detector builds
    its own variants.
  - `readme-smoke`, `security`, `image-scan` and `trace` use neither the override nor a
    cache.
  - `make trivy` runs in its own job, `image-scan`, beside `security` (DEL-07).
- **Why:**
  - The README command is still proven on every run, by the job that runs it anyway,
    and a stale annotation fails the script instead of hiding a command.
  - Building a 1.5 GB image to send one HTTP request is pure waste; the web container
    already sits on the path the check is about (nginx to the api).
  - Compiling the dependencies again in every run was most of `go vet` and
    `go test -race`. The cache keeps the clean-clone proof where it matters
    (`readme-smoke`) and speeds up the two jobs that only check code.
  - Measured on the pull request (runs 46261371177, 46261761166 attempts 1 and 2,
    46262681011): the wall time went from 304-318 s to 151 s, with `readme-smoke` the
    longest job again (148 s). Identical runs vary by about ±25 s per job.
- **Cost:**
  - `readme-smoke` alone no longer proves every README command; together with the
    `test` job it does. A block can be handed over only while that job runs it as one
    plain `run:` line.
  - README's plain `make test` (named volumes, cold caches) runs nowhere in CI: the
    `test` job runs it with `compose.ci.yaml` and the restored Go caches. The two differ
    only in how warm the caches are, since `tools/Dockerfile` leaves the module and
    build caches empty in the image, so a named volume and an empty bind mount start
    the same.
  - `make status` depends on the web container running. When it is not, it fails
    after about 8 s with "service web is not running", as before it failed on a
    refused connection.
  - Only a job's first run is fully cold. After a key change, `restore-keys` restores
    the newest cache of the same job, so only what changed is built again, and the new
    key is saved at the end. A pull request's run saves its cache for that pull
    request's merge ref only, and can restore the caches of its base branch, so the
    pull request that adds this stays cold until its own re-run, and later pull
    requests start warm once `main` has run (GitHub's "Restrictions for accessing a
    cache", https://docs.github.com/en/actions/reference/workflows-and-actions/dependency-caching#restrictions-for-accessing-a-cache,
    checked 2026-11-29). The same page says that entries "not been accessed in over 7
    days" are removed and that the default limit is "10 GB per repository".
  - The cache is not refreshed while its key holds, so packages that changed since it
    was saved rebuild on every run until `go.sum`, `tools/Dockerfile` or the lint rules
    change.
  - The jobs write the cache as root inside the toolbox. The files are world-readable
    (checked locally: a non-root `tar` read all 290 MB), so `actions/cache` can save
    them. The warm re-run of this pull request restored them in 2 to 4 s.
- **Spec:** NFR-OPS-02, NFR-OPS-01, DEL-07, NFR-SEC-07.

## D-18 Every change goes through a pull request that the user merges
- **Status:** accepted, 2026-11-29. Before slice 1 (`ai-sessions/04-audience`), the
  user's decision. Changed on 2026-11-29 in `04b-audience`, the user's decision: a slice
  opens a draft pull request at its start, and its session exports go on its branch.
- **Context:**
  - Until slice 1, Claude committed on `main` and pushed when the user asked, and the
    reviewer (D-14) ran "before the push request".
  - The user wants each piece of work on its own branch, a pull request with a
    description, CI on the pull request, the reviewer's findings on the pull request,
    and to merge every pull request themselves.
  - GitHub branch protection would enforce "no direct push to main" on the server, but
    not for this private repository on GitHub Free. GitHub's "About protected branches"
    page, in its "Who can use this feature?" box: "Protected branches are available in
    public repositories with GitHub Free and GitHub Free for organizations. Protected
    branches are also available in public and private repositories with GitHub Pro,
    GitHub Team, GitHub Enterprise Cloud, and GitHub Enterprise Server."
    (https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-protected-branches/about-protected-branches,
    checked 2026-11-29). The user turns it on when the repository goes public.
- **Options considered:**
  - The rule in CLAUDE.md only. *(raised, not chosen)*
  - The rule in CLAUDE.md, plus `permissions.deny` for `gh pr merge` and the plain
    pushes to main. *(proposed)*
  - Both, plus a hook that blocks any `git push` while `main` is checked out, because a
    bare `git push` on main names no branch and no deny pattern sees it. **(chosen by
    the user)** It is a separate hook, so the `.env` hook stays as simple as D-16 left
    it.
  - How the hook judges a push:
    - its first version read only the first push of a command, up to the next `;`,
      `&` or `|`, and the branch checked out before the command ran. The reviewer found
      that ordinary commands got past it: `git switch main && git merge --ff-only x &&
      git push`, a second push in the same command, and `main` in quotes or brackets;
    - in doubt, block (as D-16): a command that pushes is blocked when it also names
      main anywhere, switches branch, or pushes every branch. **(chosen)**
- **Decision:**
  - Every piece of work starts from an up-to-date `main` on its own branch (`s1-audience`
    for a slice, a short name such as `ci-speed` otherwise). Claude commits there and
    never on `main`.
  - When the work is done and `make verify` is green, Claude pushes the branch and opens
    a pull request whose description says what changed and why, the SPEC IDs it closes
    and starts, how it was verified, and any measurements. CI runs on the pull request.
  - A slice opens its pull request early, as a draft, so CI runs on every push and a
    problem shows up while the slice is still small. Claude pushes after each logical
    step with `make verify` green, not after every commit, and marks the pull request
    ready when the slice is done. (Before `04b-audience` the pull request opened only
    at the end, so CI ran once per slice.)
  - At the end of a slice the `slice-reviewer` runs before the pull request is marked
    ready (or opened, without a draft). Each finding is fixed or its reason written
    down, and all of them go on the pull request as one comment: severity, location,
    finding and outcome.
  - Pushed history is not rewritten (force pushes are denied anyway); review fixes are
    new commits.
  - Only the user merges. A slice's session exports are committed on its branch, so the
    pull request carries its own session record. (Before `04b-audience` the user pushed
    them to `main`.)
  - Guardrails: `permissions.deny` holds `Bash(gh pr merge*)`,
    `Bash(git push origin main*)` and `Bash(git push origin HEAD:main*)`. Claude Code
    applies a deny rule "when any subcommand matches", so `gh pr create … && gh pr
    merge` is denied too (https://code.claude.com/docs/en/permissions, "Compound
    commands", checked 2026-11-29). `.claude/hooks/block-push-main.sh` blocks a command
    with `git push` while `main` or a detached HEAD is checked out, or when the command
    also names main, switches branch (`git switch`, `git checkout`) or pushes every
    branch (`--all`, `--mirror`, `*`) (TOOL-10).
  - `git push` runs as a Bash command of its own, and `gh pr create` gets no `--base`:
    without one it uses "the repository's default branch"
    (https://cli.github.com/manual/gh_pr_create, checked 2026-11-29).
- **Why:** every change gets a diff the user reads and a CI run before it lands, and
  the user keeps the one irreversible step, the merge.
- **Cost:**
  - A pull request per piece of work, and a wait for the user's merge before the next
    piece that builds on it.
  - The draft pull request runs CI on every push. The repository is private, so the
    minutes count against the plan's quota: the last `main` run (46265299613) had six
    jobs of 1:24 to 2:19, about 15 billed minutes if each job is rounded up to the
    minute (assumption). Pushing per logical step, not per commit, keeps that down.
  - The guardrails see only the command text and the starting directory. A push hidden
    behind a variable, a script or another directory gets past them, and so does a
    merge through `gh api`. Until branch protection is on, they and CLAUDE.md are the
    only gate.
  - In doubt the hook blocks harmless commands too: a push followed by `git log main`,
    or by `gh pr create --base main` on the next line. A test pins this, as D-16 did,
    and the rule above avoids it.
  - `Bash(git push origin main*)` also blocks a branch whose name starts with `main`,
    such as `maintenance`: "A `*` in a Bash rule matches any text, including spaces",
    and the page's own example `Bash(ls*)` matches `lsof`
    (https://code.claude.com/docs/en/permissions, "Wildcard patterns", checked
    2026-11-29). The hook alone would let that push pass.
- **Spec:** TOOL-10, TOOL-09, D-14, NFR-OPS-05.

## D-19 Generated copy: GSM-7 characters in SMS, no circumflex in email (rule A)
- **Status:** accepted, 2026-11-29. Slice 2 (`ai-sessions/05-content`), the user's
  decision; built in `05b-content`.
- **Context:**
  - The user asked that the model write words such as "kar", "hala" and "adet"
    without the circumflex, leave person and brand names alone, keep the fonts able to
    show it, and make it measurable for the S3 eval. Their own observation: the apps
    they looked at write "kar zarar" and "hala" without it.
  - With the Turkish single shift table (S-09, FR-CNT-10), ç, ğ, ı, İ, ş, Ğ and Ş cost
    two septets, but â, î, û, typographic punctuation, ₺ and emoji are in no table, and
    one of them turns the whole SMS into UCS-2 (70/67 instead of 155/149): a 147-rune
    SMS with one "hâlâ" takes 3 parts where 1 would do.
  - TDK's "Düzeltme İşareti" rule 1 puts the circumflex on words that are written alike
    but differ in meaning and sound ("adet, âdet", "hala, hâlâ"), and proper names keep
    theirs (SPEC §13, Turkish spelling).
- **Options considered:**
  - A: the SMS has no character outside the tables; the email writes no circumflex,
    names exempt. **(chosen by the user)**
  - B: the SMS rule of A; the email follows TDK. *(raised, not chosen)*
  - C: only the circumflex is banned, only in the SMS; the email follows TDK. *(raised,
    not chosen)*
  - D: no rule. *(raised, not chosen)*
  - Enforcement: a rule error with repair like the other checks (D-03) **(chosen)**,
    against a prompt line alone or a silent transliteration in the backend *(not
    raised)*, which would change validated copy behind the marketer's back.
  - Scope: generated copy only **(chosen)**, not the marketer's own edits (S4).
  - The repair message names the kind and the count, never the model's words
    **(chosen)**, as the audience rule's messages already do (`internal/segment`).
- **Decision:**
  - SMS: no character outside the GSM-7 default alphabet and the Turkish single shift
    table, checked rune by rune as written; names from the brief are not exempt.
  - Email subject and body: no word with a circumflex unless the brief writes the same
    word, compared after NFC and Turkish lower-casing.
  - `campaign.contentValidator` runs it; `content.Validate`, which a manual edit runs,
    does not (the exception is written into FR-CNT-11). The content prompt states the
    rule, and `LEGAL_SMS_FOOTER` must fit the tables at startup. (The fallback name,
    added by the user on 2026-11-29 in `05b-content`, was checked too until D-23
    removed it.)
  - `content.CheckCharacters` counts per field, so EVAL-02 counts first attempts.
- **Why:**
  - SMS: a cost rule. With it, a 160-character SMS never needs more than 2 parts
    because of its copy, only because of a name.
  - Email: a style rule. The two messages of one campaign sit side by side, so the same
    word is not written two ways.
- **Cost:**
  - It goes against TDK rule 1. "hala" can mean "aunt" or "still", and "kar" "snow" or
    "profit"; the reader has only the context. The user knows and accepted it.
  - A brand with a circumflex loses it in the SMS ("Lâl" becomes "Lal").
  - A name that the brief writes without a circumflex but the model writes with one is
    rejected, and a repair attempt is spent.
  - A marketer's edit may bring the circumflex back; the SMS part line then shows the
    price.
- **Spec:** FR-CNT-17, FR-CNT-10, FR-CNT-11, EVAL-02, S-09.

## D-20 Screens are reviewed from the marketer's side, by an agent of their own
- **Status:** accepted, 2026-11-30. After slice 2 (`ai-sessions/05c-marketer-ux`), the
  user's request; the choice of a separate agent was left to Claude and accepted.
- **Context:**
  - The user and a non-technical tester looked at the S1 and S2 screens. They worked,
    but read like a debug screen: encoding names, attempt counters, repair notes written
    for the model, unfinished sentences, a counter that said "152 / 160" for an SMS
    sent as two parts.
  - The slice-reviewer (D-14) reads the diff and the SPEC. Nothing looked at the screens
    as the person who uses them, and the agent that built them judged its own work.
- **Options considered:**
  - Widen the slice-reviewer's prompt to screens. *(raised, not chosen)*
  - A separate, read-only agent for screens. **(chosen)**
- **Decision:**
  - `.claude/agents/ux-reviewer.md`, with only Read, Grep and Glob (TOOL-11).
  - It gets screenshots of every state in both widths and themes, and a manifest that
    says how each state was reached. It does not read the code or the diff: it judges
    what the marketer sees, against CASE, SPEC §4.1 and the ui-taste skill. A finding
    the skill has no rule for says so, and the skill grows from it.
  - It runs when a slice or a pull request changes a screen, before the
    slice-reviewer; its findings and their outcomes go on the pull request (PLAN §2).
- **Why:**
  - Its input, rubric and severity scale differ from the slice-reviewer's, and screens
    would crowd out the context the diff needs.
  - Not reading the code is the point: an agent that knows why the screen is so
    excuses it.
  - The first run, on the old screens and without the user's list, found 7 of the
    user's 10 points and 2 in part, and added real ones: a stale error under a valid
    brief, the phone's first screen filled by the reference column, a destructive
    brief edit announced in the quietest text. It missed a 3-4 px baseline offset, so
    the phone screens are now taken at twice the pixel density.
- **Cost:** one more agent run per screen change, and one more table on the pull
  request. It cannot take screenshots, so the main agent chooses the states; the
  manifest and its "could not check" list make a missing state visible.
- **Spec:** TOOL-11, TOOL-09, TOOL-08.

## D-21 Every content problem carries a code; the model and the marketer get their own text
- **Status:** accepted, 2026-11-30. After slice 2 (`ai-sessions/05c-marketer-ux`), the
  user's choice (option A).
- **Context:**
  - A content problem had one text, written as a repair note for the model ("â, î, û
    yerine a, i, u yazın"). The same text reached the screen on every rejected attempt,
    in red, and the tester did not understand it; the marketer cannot act on it, since
    Claude fixes it on the next attempt.
- **Options considered:**
  - A: each problem carries a stable code; the screen turns the code into a sentence
    for the marketer, and the model's repair note stays as it is. **(chosen by the
    user)**
  - B: keep one text, and put it behind a closed "notes to Claude" disclosure. *(raised,
    not chosen)*: the reader who opens it still meets the model's language.
- **Decision:**
  - `content.Problem` has `Code` beside `Field` and `Message`; the SSE `invalid` and
    `failed` events carry it, and so will the 422 of a manual edit in S4. The codes are fixed
    (`content.Code*`), and a test pins that every problem the validator can give has
    one.
  - `Message` stays the repair note, sent back to the model unchanged (FR-CNT-08).
  - The screen never shows `Message`. It maps the code to a Turkish sentence and falls
    back to a general one for a code it does not know. A rejected attempt that Claude
    will repair shows no problem list at all, only that Claude is rewriting; the list
    shows after the last attempt, when the marketer has to choose what to do.
- **Why:** two readers need two texts. A code also lets the screen and S3's eval count
  problems by kind without parsing a sentence.
- **Cost:** a code and a sentence to add for each new check, in Go and in the web app;
  an unknown code falls back to the general sentence instead of failing.
- **Spec:** FR-CNT-09, FR-CNT-11, FR-CNT-08.

## D-22 The eval runs in real time, not through the Message Batches API
- **Status:** accepted, 2026-11-30. Slice 3 (`ai-sessions/06-eval`), the user's
  decision on the agent's recommendation.
- **Context:**
  - The user asked whether the Message Batches API, at half the price, suits the eval,
    since the eval is not urgent.
  - The planned spend is about $6.5 (A-42), so batches would save about $3.
  - What batches do (SPEC §13): no streaming; most batches end within an hour, but
    results may take up to 24 hours; cache hits are best effort; and a batch "might go
    slightly over the spend limit" of the workspace.
- **Options considered:**
  - A: every eval call through batches. *(raised, not chosen)*
  - B: accuracy through batches, latency from a smaller real-time run. *(raised, not
    chosen)*
  - C: every call in real time, through the app's own adapter. **(chosen)**
- **Decision:** C. `make eval` calls the Messages API one call at a time, with the
  content call streamed, as the app does.
- **Why:**
  - A-41 picks a model by latency as well as accuracy, in both phases: audience p95
    and the content call's time to the first delta. A batch gives no per-request
    latency and cannot stream, so A would need a real-time run anyway, which is B.
  - The app streams the content call through our own incremental parser (FR-CNT-09).
    A batch would measure a different path from the one the app runs.
  - The repair loop is sequential: attempt 2 needs attempt 1's validation. In a batch,
    each repair round is another batch, and another wait of up to hours.
  - The cap stops a real-time run within one attempt (EVAL-01). A submitted batch
    cannot be stopped at a dollar amount, and may go over the workspace limit.
  - The saving is about $3 against a $20 monthly limit.
- **Cost:**
  - Full price for every call.
  - A later accuracy-only rerun with `REPEAT=3` could use batches at half the price.
    It is not planned.
- **Spec:** EVAL-01, A-42, A-41.

## D-23 A recipient without a first name gets the copy without the form of address
- **Status:** accepted, 2026-11-30. The copy work before slice 5
  (`ai-sessions/07b-marketing-copy`), the user's decision.
- **Context:**
  - Until now an empty first name rendered as `FALLBACK_FIRST_NAME`, "Değerli
    müşterimiz". The copy addresses the reader as "sen" (FR-CNT-03), so the recipient
    read "Değerli müşterimiz, sepetin seni bekliyor": a formal address followed by
    informal copy, which the user called a broken sentence (anlatım bozukluğu).
  - The slice 4 review had kept the fallback's capital ("Merhaba Değerli
    müşterimiz,") for this work (the ux-reviewer's U7).
- **Options considered:**
  - Keep the fallback name and fix its case. It keeps the clash of address forms.
  - A second template per message for recipients without a name. Rejected by the
    user: twice the copy to write, check and approve.
  - Leave out the form of address: `{{first_name}}` goes with the comma or space that
    ties it to the sentence, and where it opened the sentence the next letter becomes a
    capital. **(chosen)**
- **Decision:**
  - Without a name, `content.DropName` (and `dropName` on the screen) removes each
    `{{first_name}}` as FR-CNT-05 says: "{{first_name}}, sepetinde %30 indirim seni
    bekliyor" becomes "Sepetinde %30 indirim seni bekliyor", and "Merhaba
    {{first_name}}," becomes "Merhaba,".
  - `FALLBACK_FIRST_NAME` is gone, with its startup checks.
  - The worst case counts two renders, the longest name and none, and takes the larger
    length and the most SMS parts (FR-CNT-03): the nameless render is never longer, but
    a capital İ can move an SMS in the default alphabet to the Turkish table.
  - The content prompt tells the model that the name may be removed, so every sentence
    must read right without it, in one form of address.
- **Why:**
  - One template, one form of address, and no word the customer did not ask to be
    called.
  - The rule is mechanical and testable, the same in Go and on the screen through one
    vector file, and it never makes a message longer.
- **Cost:**
  - A sentence that leans on the name ("Sevgili {{first_name}},") reads oddly without it
    ("Sevgili,"). The prompt steers away from it, the preview's "Adı kayıtlı olmayana"
    shows it to the marketer before approval, and no validator rule blocks it.
  - Two renders to count instead of one, on both sides.
- **Spec:** FR-CNT-03, FR-CNT-05, FR-CNT-13, FR-CNT-14, FR-CNT-17, EVAL-02, §4.5.

## D-24 Claim from the queue in batches, send one message per provider request
- **Status:** accepted, 2026-12-01. Slice 5 (`ai-sessions/08-send`): the user proposed
  the batch claim, and accepted my proposal of one message per request.
- **Context:**
  - D-01 makes the `deliveries` table the queue and one worker the sender, at 100
    messages a second per channel. The user proposed claiming from the queue in batches
    and sending asynchronously, and asked how a batch request to the provider compares
    with one request per message, for partial failures, retries and idempotency.
  - The mock answers in 50-300 ms, 2% of answers take 2-3 s against a 2 s timeout, and
    1% of recipients always get a 400 (A-21). At 100/s that is about 20-40 calls in
    flight per channel, so the sender cannot call one message at a time.
  - Constraints already in the spec: the key is per message, and the same key with a
    different payload gets a 422 (FR-MCK-03); every answer is classified on its own
    (FR-SND-06); the sender's bucket has burst 1 and the mock's burst 10 (A-20).
- **Options considered:**
  - For the queue:
    1. Claim one row per query. One round trip and one lock per message, 200 claims a
       second at full rate on both channels.
    2. Claim a batch of one channel with SKIP LOCKED: about one second of work, never
       more than the free call slots, none while the channel is paused. **(chosen)**
  - For the provider:
    1. One message per request. **(chosen)**
    2. Many messages per request, as some providers offer: SES `SendBulkEmail` answers
       with one status per recipient, SendGrid takes up to 1,000 personalizations in one
       request and answers 202 for the whole of it (§13).
  - How the two provider options compare here:

    | | One message per request | Many messages per request |
    |---|---|---|
    | Partial failure | Each message has its own HTTP status, classified as FR-SND-06 says | The answer must carry a result per message, as SES does; without it, one recipient's permanent 400 fails the whole batch |
    | Timeout | Only that message's outcome is unknown | A 2 s timeout leaves every message of the batch unknown, and all of them are tried again |
    | Retry | Each message keeps its own backoff | After the first failure the messages wait for different times, so the batch falls apart and the retry is another batch |
    | Idempotency | The request's key is the message's key, and FR-MCK-03 works as written | One key per request breaks: the retry carries fewer messages, so it is "the same key with a different payload" (422), and a new key sends the accepted ones twice. The key has to move into the body, one per message |
    | Rate limit | One request is one message; the limiter and the mock count the same thing | A batch of 50 takes 50 tokens at once, and the mock's burst of 10 answers 429 to any batch above 10 |
    | 429 | That message waits, and the channel pauses (D-05) | The whole batch waits |
    | Request cost | 100 requests a second per channel over kept-alive connections, nothing locally | Fewer requests and less HTTP overhead, a real gain at millions a day |
- **Decision:**
  - The worker claims a batch of one channel at a time, and each row carries a lease
    token, so a worker whose lease ran out cannot write over the next holder's result.
    A row it did not send goes back to `queued` without an attempt.
  - Each message goes through the channel's rate limiter and is sent in its own request,
    asynchronously, with at most 64 calls in flight per channel and an HTTP client that
    keeps as many connections open (A-20).
  - Consent is read right before each call, not at the claim, so a batch never widens
    the gap A-18 accepts.
  - The provider adapter's interface takes one message. A provider with a batch API
    that reports each message apart can get an adapter that groups messages behind the
    same interface; the worker does not change.
- **Why:**
  - At 100 messages a second the only thing a batch request saves is requests, and it
    makes the two hardest parts harder: an ambiguous outcome and the idempotency key.
  - The batch claim saves the part that does cost at this rate, the database round
    trips and lock traffic of the queue.
- **Cost:**
  - Claimed rows wait under a lease until their turn, which is why a claim is kept to
    about one second of work and is handed back on a pause or a shutdown.
  - Two or three writes per message: the attempt is counted before the render and the
    call, the payload is stored at the first attempt, and the answer after the call;
    about 400 to 600 a second on both channels at full rate. Postgres carries that easily here; at a far higher rate the
    results would be written in batches too.
  - At millions of messages a day, one request per message costs real HTTP overhead; a
    batching adapter is then the next step, for a provider that reports each message.
- **Spec:** FR-SND-01, FR-SND-02, FR-SND-03, FR-SND-04, FR-SND-07, A-18, A-19, A-20, §13
  "Batch send requests".

## D-25 The SMS carries a sender ID of its own, not the sender's name
- **Status:** accepted, 2026-12-01. Slice 5 (`ai-sessions/08-send`), the user's
  decision.
- **Context:**
  - The user asked for `SENDER_NAME` to be the sender's identity in the SMS provider
    request.
  - An SMS sender is either a number or an alphanumeric sender ID, and an alphanumeric
    ID is at most 11 characters of ASCII letters, digits and spaces, with at least one
    letter (§13). `SENDER_NAME` is up to 60 characters with Turkish letters, and its
    default "Örnek Mağaza" is 12 characters with Ö and ğ.
  - In Turkey the ID must also be registered: Twilio blocks unregistered sender IDs to
    Turkish networks from 18 November 2026 (§13).
  - Evidence from real messages (the user's request): six marketing SMS the user
    received and collected came from six senders of 5, 6, 7, 7, 10 and 11 characters,
    every one in capital ASCII letters with no space. A brand whose name has Turkish
    letters writes them without (I for İ), and one sender uses all 11 characters. The
    screenshots are not in the repository.
- **Options considered:**
  - A setting of its own, `SMS_SENDER_ID`, checked at startup against the alphanumeric
    rules, with an obvious placeholder default. **(chosen)**
  - Derive it from `SENDER_NAME`: drop the Turkish letters and cut at 11. "Örnek Mağaza"
    becomes "Ornek Magaz", cut mid-word, and the marketer cannot predict what the
    customer sees.
  - Limit `SENDER_NAME` to 11 ASCII characters. The email signature and the
    unsubscribe pages would lose their Turkish letters for an SMS rule.
- **Decision:**
  - `SMS_SENDER_ID`, default `ORNEKMAGAZA`, in capitals like the senders above. Startup
    fails unless it is 1-11 characters of ASCII letters, digits and spaces with at least
    one letter. Lower case passes, since the rules allow it.
  - `SENDER_NAME` stays the email's display name and signature, and opens the
    unsubscribe pages; the email is from `SENDER_NAME` at `EMAIL_FROM_ADDRESS` (A-43).
- **Why:** each channel gets the identity its rules allow, and nothing is cut or
  converted behind the marketer's back.
- **Cost:**
  - Two settings name the sender, and nothing checks that they name the same brand.
  - Registering the ID with the Turkish operators is the sending provider's work and is
    not built here (§2.2); the mock accepts any ID that passes the startup check.
- **Spec:** FR-SND-03, A-39, A-43, §2.2, §13 "SMS sender ID".

## D-26 The send step is the live dashboard, fed by one event stream per open page
- **Status:** accepted, 2026-12-01. Slice 7 (`ai-sessions/09-dashboard`): the user
  chose where the dashboard lives and what it shows; how it is fed and how it tells a
  stalled send from a queued one are my proposals, which the user accepted with the
  plan.
- **Context:**
  - CASE step 5: "Canlı izlenir — Dashboard gönderim durumunu gösterir". Slice 5 made
    the "Gönderim" step show the send, asking for its state every 2 s, and left the
    event stream, the heartbeat and the 429s to this slice.
  - After approval the marketer is already on the "Gönderim" step, which shows the
    send's counts per channel.
  - Slice 5 calls a send "Bekliyor" when nothing went out for a minute. The queue takes
    each channel's due messages oldest first (FR-SND-01), across campaigns, so a
    campaign approved behind a large one waits with nothing wrong, and the screen
    called it stalled (noted in `08-send`).
- **Options considered:**
  - Where the dashboard lives:
    1. The "Gönderim" step itself, titled "Gönderim panosu" so that the screen says it
       is the dashboard. **(chosen by the user)**
    2. A page of its own per campaign, with the step keeping a summary. The same
       numbers would be on two screens, one click apart.
    3. One dashboard of every campaign, beside the step. Nothing in CASE asks to
       compare campaigns, and the single worker's state shows on every campaign anyway.
  - How it is fed:
    1. SSE from the api, each open stream reading the state from the database once a
       second (A-22). **(chosen)**
    2. The worker notifies through Postgres `LISTEN/NOTIFY`, and the api fans out. It
       sends fewer reads, but at 100 messages a second per channel a notification per
       change is more traffic than a read per second, and it needs a coalescing layer
       and a listener connection that must survive restarts.
    3. WebSocket. Nothing goes from the page to the server, so it adds a protocol and
       nginx settings for nothing.
    4. Keep asking every 2 s (slice 5). Updates come up to 2 s late, and every page
       pays for a request per ask.
  - How a stalled send is told from a queued one:
    1. The worker's heartbeat, plus the count of other campaigns' messages that the
       queue takes before this campaign's next one, per channel. **(chosen)**
    2. The heartbeat alone. A worker busy with another campaign and a worker that gets
       nothing out signal alike.
    3. The one-minute timer alone (slice 5). It calls a queued campaign stalled.
- **Decision:**
  - `GET /api/campaigns/{id}/events` sends the state that `GET .../stats` gives: on
    connect, then whenever it changed, apart from the server's time. A comment every
    15 s keeps an idle connection open. The stream ends after the completed state,
    and the page does not connect again; it also ends after 10 minutes, and the
    browser connects again and gets the full state.
  - The state carries, per channel, the messages ahead from other campaigns, the
    throughput over the last 10 s, the 429 answers this campaign's messages got, and
    the channel's pause; and the worker's last heartbeat, stale after 15 s.
  - The status word follows the first match: a stale heartbeat ("Durdu", with a
    banner), the campaign's own messages going out ("Gönderiliyor"; a channel that
    waits behind others says so on its line), messages ahead and none going out
    ("Sırada", in the info tone), none out for a minute ("Bekliyor", with the cause the
    numbers show). A pause shows on its channel's line only.
  - The dashboard counts 429 answers, not pauses: a channel's 64 calls in flight can
    get several 429s for one pause, and only the answers are kept per campaign
    (`deliveries.rate_limited`); the pause is per channel, for every campaign
    (`channel_state`).
- **Why:**
  - One screen holds the send from approval to the end, and its title tells the
    marketer it is the dashboard.
  - A read per second per open page is cheap at the handful of marketers this serves,
    and it needs nothing beyond the database the send already writes.
  - The marketer gets the cause of a wait, not only that it waits.
- **Cost:**
  - Each open page costs a few queries a second, and the count of messages ahead
    grows with the queue in front. At hundreds of open pages, or a queue of millions,
    one reader per campaign would fan out to its pages, and the count would stop at a
    cap.
  - The heartbeat says the send loop runs, not that every part of it works; a loop
    that runs but cannot reach the provider shows as "Bekliyor" with its retries.
- **Spec:** FR-OBS-01, FR-SND-07, FR-SND-09, A-22, A-23, §4.1 steps 6 and 7.

## D-27 API document: OpenAPI 3.1 written by hand, held to the code by tests
- **Status:** accepted, 2026-12-02. After slice 8 (`ai-sessions/10b-dev-tools`), at the
  user's request: an API document chosen as Go commonly does it ("I used Swagger, but
  OpenAPI is fine too") that cannot drift from the code, a test that the routes match
  it, the tests' real answers validated against it where possible, and a page to try it
  in a browser.
- **Context:**
  - The api serves 20 routes on the stdlib ServeMux (D-11): the campaign API, two
    recipient pages, the status report, health, readiness and metrics. Two of them
    stream (SSE), two answer HTML and one redirects.
  - The ServeMux cannot list its routes (`go doc net/http.ServeMux`, Go 1.27.4: only
    `Handle`, `HandleFunc`, `Handler` and `ServeHTTP`).
  - Checked 2026-12-02 on proxy.golang.org: swaggo/swag's latest release is v1.16.6,
    which writes Swagger 2.0; its OpenAPI 3 line is still a release candidate,
    v2.0.0-rc6 (2026-09-13). kin-openapi is at v0.153.0 (2026-11-07), and its README
    lists OpenAPI 3.0 and 3.1, with JSON Schema 2020-12 validation for 3.1
    (https://github.com/getkin/kin-openapi, at that tag).
- **Options considered:**
  - swaggo: annotations in comments, generated into Swagger 2.0. Common in Go, and what
    the user had used. The comments are not compiled or checked against the routes, so
    they drift like any comment; the stable line is Swagger 2.0, the older format, and
    the 3.x line is not released.
  - Code-first frameworks (huma, or a reflection-based generator): the document comes
    from the handlers' types. Every handler would be rewritten into the framework's
    shape, and the SSE streams, the HTML pages and the redirect fit it poorly.
  - Spec-first with generated server code (oapi-codegen): the handlers would move onto
    generated interfaces, a rewrite of the HTTP layer for the same result as below.
  - An OpenAPI 3.1 document written by hand, kept true by tests that use kin-openapi.
    **(chosen)**
- **Decision:**
  - `backend/api/openapi.yaml` describes every route of the api process and no other;
    the worker's and the mock provider's routes are internal and left out. The schemas
    of the JSON bodies forbid fields they do not list, and each error answer lists the
    `code`s its status can carry; the one-click unsubscribe form is read and thrown
    away, so its schema forbids nothing. Every campaign operation lists 499, the
    status the api answers when the client goes away midway. The streams list their
    events under `x-events`, each with the schema of its `data`: OpenAPI 3.1 has no
    field for a stream's events. 3.2 added one, `itemSchema`, which kin-openapi
    v0.153.0 supports "partially" (its README, checked 2026-12-02).
  - The route registrars take a small `obs.Mux` interface instead of `*http.ServeMux`.
    The route test runs the api's real `register` with a recording mux and compares the
    patterns with the document's operations, both ways.
  - `internal/openapitest` wraps the handlers of the api's test harnesses (campaign,
    status, sender and `cmd/api`). After each answer it finds the operation with a
    ServeMux built from the document, so it routes as the api does, and checks the
    answer: the status, the headers the document lists, the body with its formats, and
    each event of a stream. A request the api accepted (2xx or 3xx) must match the
    document too; refused requests are not checked, since tests send malformed ones on
    purpose. A mismatch fails the test. Harnesses that mix in routes of their own
    (`httpapi_test.go`'s panic and error routes) or serve the worker's health routes
    too (`obs`, `store`) are not wrapped.
  - One test walks a campaign from brief to unsubscribe through the real wiring,
    calls every operation at least once and finds `X-Request-ID` on every answer;
    another proves the check rejects each kind of drift, each for its own reason (a
    test that passes because the check is blind proves nothing).
  - kin-openapi is imported only from test code and from `internal/openapitest`, so
    no binary links it: depguard in `backend/.golangci.yml` refuses both in any other
    non-test file (checked once with a planted import, which it caught), and
    `go list -deps ./cmd/...` lists none of its packages.
  - Swagger UI serves the same file (D-28).
- **Why:**
  - The tests, not a reviewer's eye, keep the document and the code together: a route,
    a field, a status or an error code that one has and the other lacks fails
    `make test`. When the document and the code disagree, CLAUDE.md's rule applies:
    fix one of them in the same change.
  - No handler changes shape, and the document can describe the streams, the pages and
    the redirect as they are.
  - OpenAPI 3.1 is what both tools here handle in full: kin-openapi validates it with
    JSON Schema 2020-12, and Swagger UI 5.36.0 rendered the document as "OAS 3.1"
    (seen 2026-12-02).
- **Cost:**
  - The document is written and kept by hand. A new route or field fails the tests
    until it is described; that is the point, but it is work.
  - The answers are checked only where a wrapped harness asks. A status the code can
    return but no test reaches (most 500s and 499s, the LLM's 502 to 504) is described
    from the code, not proven by an answer. The walk proves every operation once, on
    its happy path.
  - kin-openapi needs `go.yaml.in/yaml/v4` v4.0.0, so that indirect module, which the
    Claude SDK links into the api, moved from v4.0.0-rc.2 to the release.
  - `x-events` is our own extension: other tools show it but do not check it.
- **Spec:** NFR-OPS-06.

## D-28 Developer tools: Swagger UI and a database port, opt-in, on 127.0.0.1 only
- **Status:** accepted, 2026-12-02. After slice 8 (`ai-sessions/10b-dev-tools`). The
  user asked for a browser page to try the API in and for database access from a client
  such as DBeaver: both optional, both on localhost only, Postgres still unpublished by
  default, any new image pinned and scanned by Trivy. The user chose the profile with a
  database proxy, port 5433 for it ("whoever opens it may have a Postgres on 5432") and
  8088 for Swagger UI, and no read-only database role.
- **Context:**
  - Postgres not being published is what D-12 relies on: its password is a public
    local default.
  - A compose profile can add services, but not ports to a service that runs without
    it: `profiles` is an attribute of a whole service (assumption, from the compose
    file format; the Docker documentation was not checked for it).
  - Swagger UI's own image (`swaggerapi/swagger-ui:v5.36.0`) failed Trivy on
    2026-12-02 with HIGH and CRITICAL findings in its Alpine packages (libxml2,
    busybox), on nginx 1.31.9, a mainline release.
  - Swagger UI on a port of its own calls the api cross-origin, so "Try it out" would
    need CORS on the api.
  - A plain `docker compose down` leaves the services of a profile running (checked
    with compose v5.7.1).
- **Options considered:**
  - How the tools are switched on:
    1. A `devtools` profile with both services, the way the `test` and `eval` profiles
       already work; the database is reached through a small TCP proxy, since a
       profile cannot add a port to `db`. **(chosen by the user)**
    2. An override file (`compose.devtools.yaml`) that adds the port to `db` and the
       Swagger UI service. No proxy, but every compose command then needs both `-f`
       flags, and a `down` without them leaves the tools behind.
    3. Ports on `db` always, on 127.0.0.1. Rejected by the request: the database stays
       unpublished by default.
  - Where Swagger UI gets the api:
    1. Its nginx proxies every api route to the api, and the document's server is its
       own origin. **(chosen)**
    2. CORS on the api for Swagger UI's origin. It opens the api to cross-origin calls
       for a development tool.
    3. Swagger UI served by the api or the web image. It would ship in the images that
       run in production, behind a flag.
  - Swagger UI's image:
    1. Run `swaggerapi/swagger-ui`. It fails the scan, and its nginx is a mainline
       release where the web image stays on stable (D-11).
    2. Copy Swagger UI's built files from that image, pinned by digest, onto the web
       image's nginx 1.30.8, with `apk upgrade`. **(chosen)**
    3. Install `swagger-ui-dist` from npm in a build stage: one more npm lock file to
       audit and update, for the same files.
- **Decision:**
  - The `devtools` profile holds `api-docs` and `db-proxy`, one image
    (`tools/devtools`, `scc-devtools:local`), each with its own nginx configuration.
    `docker compose --profile devtools up -d` starts them, `docker compose up -d
    api-docs` (or `db-proxy`) one of them, and `docker compose --profile devtools down`
    stops everything.
  - Every published port binds 127.0.0.1: Swagger UI on `${API_DOCS_PORT:-8088}`, the
    database proxy on `${DB_PROXY_PORT:-5433}`. The `db` service itself publishes
    nothing. A shell test fails on a port without 127.0.0.1, on a published database
    service, and on a service in the host's network.
  - `api-docs` serves the repo's `backend/api/openapi.yaml`, mounted read-only, so the
    page shows the file the tests check. Its CSP allows only its own origin, and the
    validator badge is off: Swagger UI would otherwise send the document's address to
    validator.swagger.io, which the CSP caught on the first try.
  - Both run nginx as its unprivileged user on a read-only root with a tmpfs `/tmp`,
    with every capability dropped. The image is in `SCAN_IMAGES`, built by `make trivy`,
    and its directory is in Dependabot's docker list; a shell test checks the digest
    pin, the `apk upgrade`, and that its nginx tag is the web image's. Dependabot's
    docker group is there to move both tags in one pull request (D-15).
  - Another shell test checks that every path of the document goes through a
    location of the proxy to the api, so a new route cannot be missing from "Try it
    out".
  - DBeaver logs in with the app's own Postgres user and the local password (D-12): no
    second, read-only role.
  - `make smoke`, and with it `make verify`, starts both on the running stack and runs
    `make devtools-check`; CI runs the README's commands for them.
- **Why:**
  - Off by default and on 127.0.0.1 only when on, so the default stack's exposure does
    not change and the open tools reach only this machine.
  - One mechanism for both tools, the one the repo already uses for optional services.
  - No CORS on the api and no development tool in the production images.
  - The page runs on a base image that is already pinned, upgraded and scanned.
- **Cost:**
  - One more image to build and scan, and one more hop to Postgres (nginx's stream
    proxy); neither matters on a developer's machine.
  - While `db-proxy` runs, any program on the same machine can log in with the public
    local password, and write: the app's user owns the schema. Real data never lives
    in this database (D-12, D-15).
  - "Try it out" changes the local data as the app does; an approval sends to the mock
    provider.
  - A plain `docker compose down` does not stop the tools; the README says to add the
    profile.
  - Swagger UI's files are copied by name; a release that renames them fails the
    image build, not silently.
- **Spec:** NFR-OPS-07, A-31; D-12, D-15.

## D-29 Scheduled send: the time lives in the queue, the audience freezes at approval
- **Status:** accepted, 2026-12-02. Bonus B-1 (`ai-sessions/11-bonus-schedule`). The
  user's decisions: "Hemen" stays the default and the flow without a time does not
  change; the time is in Europe/Istanbul; the audience still freezes at approval and
  consent is checked again at send; nothing is taken before the time; at least 5
  minutes and at most 7 days ahead, the 7 days because the frozen audience goes stale;
  a cancel works until the worker takes the first message; a send whose time passed
  while the worker was not running is shown as late and can be cancelled, and nothing
  expires by itself.
- **Context:**
  - CASE lists scheduled send as a bonus.
  - D-07 freezes the audience at approval and names the cost for B-1: the frozen
    audience ages until the send.
  - The worker claims a delivery when its `next_attempt_at` has come (D-01); nothing
    else in the send path holds a time.
  - The approval record is final: a trigger refuses any update (D-06).
  - The marketer thinks in Türkiye time, whatever zone the browser is in;
    `DISPLAY_TZ` (Europe/Istanbul by default) already formats every time on the
    screens (FR-AUD-08).
- **Options considered:**
  - When the audience is fixed:
    1. At approval, as for a send now, with consent read again before each message
       (A-18). **(chosen by the user)**
    2. At the send time. The marketer would approve a count the send may then exceed,
       which D-07 rules out. *(not raised)*
    3. At approval, with the rule run again at the send time to drop who no longer
       matches. Fresher, but a second count that nobody approved, and the screen's
       "did not buy" changes after the approval. *(not raised)*
  - How far ahead:
    1. No bound, or 30 days. The rule's windows are counted at approval ("added to the
       cart within 30 days, bought nothing"); someone who buys after the approval
       still gets the message, and the longer the wait, the more such people there
       are.
    2. At most 7 days. **(chosen by the user, for that staleness)**
  - How soon:
    1. Any time after now. A time a few seconds ahead is "now" with a different
       button, and can pass while the approval runs.
    2. At least 5 minutes after the approval. **(chosen by the user)** A time sooner
       than that is what "Hemen" is for, and five minutes leave time to cancel a time
       picked by mistake.
  - Where the time lives:
    1. On the approval (`send_at`, written with the record) and on each delivery
       (`next_attempt_at = send_at` at the freeze); the claim checks both. **(chosen)**
    2. A timer in the worker, or a scheduler that enqueues at the time. A timer is lost
       when the worker restarts, and enqueueing outside the approval transaction
       breaks FR-APR-04 (only the approval creates deliveries).
    3. A campaign state `scheduled`. One more state that every check of "approved" must
       know, for what the approval and the deliveries already hold. The campaign stays
       `approved` until the first claim moves it to `sending`, as today.
  - Until when a cancel works:
    1. Until the send time (SPEC's first text). A worker that was not running at the
       time would leave a send that can neither be cancelled nor has started.
    2. Until the worker takes the first message, which is when the claim moves the
       campaign to `sending`. **(chosen by the user)**
  - A send whose time passed while the worker was not running:
    1. It expires after a grace time. The app would decide for the marketer, with a
       threshold that fits no campaign well. *(not raised)*
    2. It goes out when the worker comes back. Until then the dashboard says plainly
       that it is late and why, and the marketer can cancel it. **(chosen by the
       user)**
  - The time's zone on the way to the server:
    1. The browser's zone, or RFC 3339 with the browser's offset. A marketer whose
       laptop is set to another zone would schedule at another hour.
    2. The wall time as typed (`2026-12-05T09:00`), read by the server in
       `DISPLAY_TZ`. **(chosen)** The answers carry RFC 3339 times with the zone's
       name, as everywhere else.
- **Decision:**
  - The approve request takes an optional `send_at`. Without it nothing changes. With
    it, a time less than 5 minutes or more than 7 days after the approval's own time is
    refused (422 `send_at_too_soon`, `send_at_too_late`) and nothing is approved. The
    check runs after the repeat check, so a repeated approval returns the first one,
    even once its time has passed (FR-APR-03).
  - The record keeps `send_at`, and the freeze writes it as each delivery's
    `next_attempt_at`. The claim takes a delivery only when that time has come and its
    approval's `send_at` has too, so a delivery written with a wrong time still waits.
  - Consent: each message checks it again right before its call (FR-SND-04, A-18), so
    a recipient who revokes it while the send waits is `skipped_no_consent`. The
    audience is not counted again: nobody is added after the approval.
  - Cancel: `POST /api/campaigns/{id}/cancel`. One transaction locks the campaign's
    deliveries, then the campaign, in the claim's own order, so the two cannot
    deadlock. If the campaign is still `approved`, every delivery and the campaign
    become `cancelled`; if the claim took a message first, the cancel answers 409
    `send_started`, and everything is sent. It is all or nothing either way. A campaign
    sent on approval cannot be cancelled (409 `not_scheduled`), and a cancelled
    campaign is final.
  - A late send is never dropped by the app. The dashboard shows the start time, says
    when that time passed without a start and why (the worker's heartbeat, D-26), and
    keeps the cancel button until the first message is taken.
  - `scc_queue_depth` leaves out a send scheduled for later until its time, with the
    claim's own guard on `send_at`, so a send scheduled for next week does not look like
    a backlog. Retries waiting out their backoff still count, as before B-1.
- **Why:**
  - The approval stays the one place that freezes and enqueues, and the time lives in
    the rows the worker already reads, so a restart loses nothing.
  - The marketer approves a number, and the send never goes to more people than that;
    the only people who drop out are those who revoke consent.
  - The cancel and the claim lock the same rows in the same order, so a cancel at the
    send time either stops everything or nothing.
  - A late send is a business call (a "tonight only" offer may be worthless the next
    morning, a newsletter is not), so the marketer makes it.
- **Cost:**
  - The audience is up to 7 days old when it is sent; who bought meanwhile still gets
    a "you left it in the cart" message. The approval step says the audience is frozen
    at approval and that only those who revoke consent drop out.
  - A late send goes out late unless someone cancels it. No automatic expiry
    (`docs/LIMITATIONS.md`).
  - No change of time and no new approval after a cancel: one approval per campaign
    (D-06). Sending it after all means a new campaign from the same brief
    (`docs/LIMITATIONS.md`).
  - A cancel holds a row lock on each of the campaign's deliveries for a moment.
  - The API takes a time without an offset; it only means something with the zone the
    answers name.
- **Spec:** B-1, FR-APR-03, FR-APR-04, FR-SND-04, FR-OBS-01, FR-OBS-02, A-18; D-01,
  D-06, D-07, D-26.

## D-30 README demo: a Playwright recording of the real app, kept as a GIF only
- **Status:** accepted, 2026-12-02 (`ai-sessions/11c-demo-gif`).
- **Context:**
  - The user asked for a short demo GIF at the top of the README: the app's real
    screen, not a made-up promotional video, recorded with Playwright from the
    running stack on the real Claude API, 30 to 60 seconds, small enough to open on
    GitHub. The user chose the dark theme, a visible cursor and a 5 MB budget.
  - Playwright 1.65 hands over each frame of a page with the time it was drawn
    (`page.screencast`) and can draw a cursor that moves to each click
    (`showActions`): https://playwright.dev/docs/videos, checked 2026-12-02, then
    confirmed in the types of the installed 1.65.1.
  - After seeing the GIF, the user chose to keep only the GIF and its caption in the
    repository, which is the product, and then to keep the code that made it in the
    history: commit 249b183 adds the recorder and the encoder as they were built, and
    1ef2ce1 takes them out again.
- **Options considered:**
  1. Playwright drives the real flow on the running stack, its screencast frames are
     kept with their times, and ffmpeg and gifsicle make the GIF. **(chosen by the
     user)**
  2. HyperFrames (HeyGen), which renders HTML compositions to video
     (https://github.com/heygen-com/hyperframes, checked 2026-12-02). It makes an
     authored video, the opposite of a recording of the app.
  3. A screen recorded by hand. It is the same screen, but with no record of how it
     was driven.
- **Decision:** `docs/media/demo.gif`, recorded on 2026-12-02: the sample campaign
  from the brief to the completed send, in the dark theme the user chose, 45.5 s,
  1.9 MB, 960×600, nothing sped up. The recorder and the encoder are not in the
  repository's tree, only in its history (249b183).
- **Why:**
  - The GIF cannot show a screen the app does not have. Playwright drives it the way
    the e2e tests drive the app, with the version the repo already pins.
  - Nothing is stubbed: the audience, the copy, the dashboard and the send are the
    stack's own, unlike the README screenshots, whose times and dashboard are fixed
    (A-33).
- **Cost:**
  - No command makes the GIF again. A new one means taking the recorder out of
    249b183 and running it, and on the real API a take costs about 5 to 10 cents
    (estimate, from the token sizes and prices in `eval/prices.json`).
  - Every GIF committed stays in the history, about 2 MB each.
  - The demo shows the dark theme and the screenshots the light one.
- **Spec:** NFR-OPS-09, NFR-OPS-04, A-33.
