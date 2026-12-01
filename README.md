# Smart Campaign Composer

A marketer writes a campaign brief in plain language. Claude turns it into an audience
rule and SMS/email copy, a human approves it, and the messages go through a queue to a
mock provider while a dashboard shows live status. Vue frontend, Go backend; everything
runs in Docker.

> **Status:** the core is done: slices 0-8 (slice 6 was merged into slice 5). A brief
> becomes a validated audience rule, counted per channel on 5,000 seeded users, and
> then an SMS and an email that stream onto the screen field by field and pass the
> backend's checks before approval opens. The eval compared the three Claude models on
> 26 briefs and chose the models in D-09. Once approved, the messages go through the
> queue to the mock provider, with its failures, and the send step is a live
> dashboard. "Not done" at the end lists what is still open: the bonuses.

- Requirements: [`docs/SPEC.md`](docs/SPEC.md) (the case brief is
  [`docs/CASE.md`](docs/CASE.md))
- Decisions: [`DECISIONS.md`](DECISIONS.md)
- Delivery order: [`docs/PLAN.md`](docs/PLAN.md)
- The Claude Code sessions that built it: [`ai-sessions/`](ai-sessions/README.md)

On this page: [Architecture](#architecture), [Setup](#setup),
[Beyond the happy path](#beyond-the-happy-path), [Measurements](#measurements),
[Security](#security), [Known limitations](#known-limitations), [Runbook](#runbook),
[AI tooling](#ai-tooling), [Looking back](#looking-back), [Sources](#sources),
[Not done](#not-done).

## Architecture
```mermaid
flowchart LR
  browser[Browser] -->|localhost:8080| web["web: nginx and the Vue build"]
  web -->|"/api, /r/, event streams"| api["api (Go)"]
  api -->|"structured output, streamed"| llm["Claude API, or the demo LLM in the api"]
  api --> db[("Postgres: the data and the queue")]
  worker["worker (Go): the sender"] -->|"claim with a lease, record"| db
  worker -->|"one request per message, Idempotency-Key"| mock[mock-provider]
  jobs["migrate and seed: one-shot jobs"] --> db
```

- **Seven compose services**, all from this repo: Postgres, two one-shot jobs
  (migrations, seed data), the api, the worker, the mock provider, and nginx serving
  the Vue app and proxying the api. One Go module builds every backend binary into one
  image (`backend/cmd/*`).
- **One campaign row carries the flow:** brief, audience rule, copy, approval, send.
  The rule and the copy come from Claude as JSON that the backend decodes strictly and
  validates before anything uses it; a failed check goes back to Claude, up to 3
  attempts (D-03). The rule is a flat list of whitelisted field and operator pairs,
  compiled to fixed SQL fragments with bound values; consent is added by code, never
  by the rule (D-02).
- **Approval is one transaction:** it checks the content hash, counts the audience
  again, and writes the approval record and one `deliveries` row per person and
  channel. Those rows are the queue: there is no separate broker and no step between
  "approved" and "queued" (D-01, D-06, D-07).
- **The worker** claims batches with `FOR UPDATE SKIP LOCKED` and a lease, at most 100
  messages a second per channel, and sends each message in its own request with an
  idempotency key, after checking consent again (D-05, D-24). One worker sends at a
  time, under a Postgres advisory lock.
- **The dashboard** is an event stream from the api that reads the deliveries once a
  second (D-26); the api, the worker and the mock provider serve `/healthz`, `/readyz`
  and `/metrics`.
- **What runs where in tests:** the LLM is always the mock and the provider the mock
  provider, so no test needs a key (D-10).

## Setup
You need Docker (with compose v2), make and git. Running and testing the app needs
nothing else on the host: every build and test runs in containers. CI runs every `sh`
block below, in order, on a fresh checkout (`scripts/readme-commands`). Two blocks
are not run there: `git clone`, because CI is already a checkout, and `make test`, which
the CI `test` job already runs on the same checkout, with its Go caches warm, so the
README run leaves it to that job instead of running it twice (D-17).

Two repo scripts run on the host instead, because they drive Docker or rewrite files in
the repo: `scripts/readme-commands` needs bash and jq, and `scripts/scrub-sessions`
needs bash and perl. Contributors and CI use them; running the app does not.

<!-- ci-skip: CI is already a checkout of the repo -->
```sh
git clone https://github.com/orhanyarkin/smart-campaign-composer.git
cd smart-campaign-composer
```

### Run
One command starts everything: Postgres, the migrations, the seed job, the api, the
worker, the mock provider and the web UI. No `.env` is needed; every setting has a
local default (`.env.example` lists them all). The first start builds the images and
takes a few minutes.

<!-- ci: background -->
```sh
docker compose up
```

Open http://localhost:8080 and write a brief, for example the CASE sample: "Son 30
günde sepetine ürün ekleyip alışveriş yapmayan İstanbul'daki kullanıcılara %30 indirim
hatırlatması gönder." "Kitleyi çıkar" turns it into an audience rule, shows it as one
plain Turkish sentence with its conditions, and counts the users per channel (consent
and a contact applied). A brief that asks for something the rule cannot express, such
as income or gender, is blocked and the screen lists the fields that can be used.

"Mesajları üret" then writes the SMS and the email. The brief stays in view on the
left; on the right the SMS and the email fill as Claude writes them, shown as the
audience's longest name gets them, with the link and the legal footer, and with what
the app adds marked. A status line says what is happening ("Mesajlar yazılıyor"), with
the attempt and the elapsed time against the 3-minute limit beside it in words, and
"İptal". The screen names no model: the model comes from the configuration, and the
messages carry one plain label, "Yapay zekâ ile hazırlandı". Once the copy has passed the checks, the SMS says how many
messages it goes out as for the longest name ("En uzun isimle 2 SMS olarak gidecek."),
and its "SMS ayrıntıları" holds the worst-case length against the limit (SMS 160,
subject 80) and why: Turkish letters cost
two units with the Turkish character table (155 in one part, 149 per part when split),
and a character outside the table turns the SMS into Unicode (70 and 67). These numbers
come from 3GPP TS 23.038 as Android's `GsmAlphabet.java` implements it, and Turkish
networks turn that table on; the sources, checked 2026-11-29, are in SPEC §13 ("SMS
encoding"). The count is information: operators may bill differently (SPEC S-10). The
backend checks the copy before anything uses it: the JSON shape, the two variables
`{{first_name}}` and `{{campaign_url}}`, no link of its own, every percentage, amount
and date from the brief, the limits, and plain characters (no â, î or û, and in the SMS
no typographic punctuation, ₺ or emoji). A rejected answer stays on screen, dimmed,
while Claude gets the problems back for a second and a third attempt; it is not shown
as an error, since the marketer has nothing to fix (D-21). "Onaya geç" appears only
after the backend has validated the copy.

When a generation ends without copy, the partial text is cleared and the panel says
what happened, that nothing was saved, and what to do next: Claude could not meet the
rules in 3 attempts (with the last problems, in the marketer's words), refused the
brief, ran out of time, could not be reached, or the connection broke; "İptal" stops it
at once. When the Claude API rejects the request itself (a wrong key, model or setting),
both steps say that the AI's settings have a problem, the brief is fine, and to tell the
technical team; trying again gets the same answer until the setting is fixed, so the
retry is not the main action (`llm_rejected`). An audience whose
longest name leaves too little room in the SMS is stopped before any call to Claude.

Then the marketer reviews and approves. A switch above the checked messages renders
them for the audience's longest name or for someone without a name, who gets them
without the form of address: "{{first_name}}, sepetinde ..." becomes "Sepetinde ..."
(D-23). "Düzenle" turns a message into its edit field in place; while
the marketer types, the SMS says how many messages it goes out as and why, and names the
characters that cost more (an emoji, a circumflex), with what it would cost without
them. An edit may hold those characters: the plain-character rule binds only what Claude
writes (D-19), and every save is checked again with the other rules over the copy it was
based on, so a save from a stale tab gets the current copy instead (FR-CNT-11).
"Onaya geç" opens the approval: the channels come selected from the brief, each with
its count made again, and the messages that will go out are shown. "Onayla" counts the
audience once more and freezes it into the send queue in one transaction (D-06, D-07).
If it grew, nothing is approved and the screen shows both counts and asks again; if it
shrank, it passes and both counts stay on screen; if a longer name made a message too
long, the message's edit opens and says by how much. After approval the brief, the
audience and the messages cannot change (the API answers 409, and a database trigger
refuses it too), and the screens show the frozen counts.

The worker then sends. It claims the frozen deliveries from the Postgres queue in
batches, one channel at a time, and sends each message in a request of its own to the
mock provider, at most 100 a second per channel (D-01, D-24). The limiter lives in the
worker, so one worker sends at a time: it holds a Postgres advisory lock while it sends,
and a second worker on the same database stands by until the first stops. Every
attempt reads the recipient's consent again right before the call; the first one
renders the message for its recipient, checks its length and stores it, and every
retry sends that same body
with the same idempotency key, so a lost answer or a worker killed mid-send never
delivers a message twice (D-05). Like a real provider, the mock fails, answers late and
says 429 now and then (`MOCK_*` in `.env.example`, A-21): a 5xx, a timeout or a lost
answer is tried again after a growing, random wait (up to 5 attempts), a 429 pauses the
whole channel for its Retry-After (up to 20 times), and a refused address fails at once.
When the last attempt ends without an answer, the message may have gone, so one
confirming call with the same key follows: the provider answers with its original
result if it took the message. If that call gets no answer either, the delivery ends
"sonucu bilinmiyor", never "failed" (D-05). This relies on the mock honouring the key;
most real SMS providers take none, and their adapter would ask for the message's status
by its id instead.
Each SMS is counted in parts on the text that goes out. The SMS carries the sender ID
`SMS_SENDER_ID` (at most 11 ASCII letters, digits and spaces), not `SENDER_NAME`, which
signs the email (D-25).

**The dashboard** (FR-OBS-01, D-26). Once approved, the "Gönderim" step is the
"Gönderim panosu". It follows `GET /api/campaigns/{id}/events`, an event stream that
sends the send's state on connect and each change within a second, and ends once the
campaign completed. A table holds the counts, a column per channel: approved, sent (for
SMS with the SMS that went out, each counted on the text sent), still to send (with the
retries), outcome unknown, and not sent (each kind apart); below it the throughput over
the last 10 s, how many 429 answers the provider's rate limit gave (each pauses the
channel; answers to calls in flight together share one pause), and a pause
that lasts. The status
word says what the send waits for: "Durdu" with a banner when the worker's heartbeat
(written every 5 s) is more than 15 s old; "Gönderiliyor" while messages go out;
"Sırada" while other campaigns' messages go first, with their count; "Bekliyor", with
the cause, when none went out for a minute. At the end one line per channel says the
result ("SMS: onaylanan 246 kişiden 240 kişiye 251 SMS gönderildi, 6 kişiye
gönderilmedi."). "Gönderildi" means the provider accepted the message; no delivery
report says it reached the phone (§2.2 of the spec). The status page shows the
heartbeat too. There is no frequency cap yet (S-04): a new campaign is a new send, so
people who got an earlier campaign get the new one too.

**Demo mode.** With no API key the app uses a demo LLM. It reads the brief with keyword
rules over a small Turkish vocabulary: city names, "son N gün/hafta/ay", sepet,
alışveriş or satın alma, ürün görüntüleme, ages ("25-40 yaş", "30 yaş üstü"), "en az N
kez", SMS and e-posta. It is not language understanding: a brief outside that
vocabulary comes back as unsupported. Its copy is a few fixed Turkish sentences around
the brief's own percentage, amount and date, with the longest SMS variant that fits
the audience's budget, streamed in small pieces so the screen fills the way it does
with Claude. To use Claude instead, put `LLM_PROVIDER=anthropic` and
`ANTHROPIC_API_KEY` in `.env`. Then one audience or content run makes at most
`3 × (1 + LLM_MAX_RETRIES)` HTTP requests, 9 by default, and gets at most 3 billed
answers, assuming that a request failing with 429, 5xx or a dropped connection is not
billed.

http://localhost:8080/durum shows whether the UI reaches the api through nginx, whether
the api reaches the database, whether the migrations are current, how many users the
seed loaded, and which LLM provider is active. The same check from a terminal:

```sh
make status
```

And the same through a real browser: the Playwright test, in its pinned image, against
the running stack.

```sh
make e2e
```

Stop it with Ctrl+C, or from another terminal:

```sh
docker compose down
```

The UI is on `127.0.0.1:8080`, the api on `8081`, the worker on `8082` and the mock
provider on `8090`; the last three serve `/healthz`, `/readyz` and `/metrics`. Postgres
is not published to the host. Every process counts its HTTP requests
(`scc_http_requests_total`); the api's `/metrics` adds the LLM calls
(`scc_llm_attempts_total`, `scc_llm_request_duration_seconds`), and the worker's the send:
`scc_deliveries_total` (each delivery's end), `scc_provider_requests_total` and
`scc_provider_request_duration_seconds` (each provider call and what its answer meant),
`scc_queue_depth` and `scc_channel_paused` (FR-OBS-02). Labels come from fixed sets
(channel, state, answer class, route pattern), never a campaign, a user or a path.

**The database password is for local development only** (D-12). Compose defaults
`POSTGRES_PASSWORD` to `scc-local-dev-only`, and the app refuses to start with that
value when `APP_ENV=production`. Postgres takes the password only when its data volume
is first created: after changing it, run `docker compose down -v`, which also deletes
the local data. (The image's variables "only have an effect if you start the container
with a data directory that is empty": the postgres image documentation,
https://hub.docker.com/_/postgres, checked 2026-11-28.)

### Screens
The sample brief in the light theme, from the e2e test against the running stack. CI
compares them on every run and fails when one is stale; `make e2e` elsewhere drives
the screens without comparing them, since fonts can render a few pixels apart on
another architecture, such as an Apple Silicon Mac. `make screenshots` rewrites them
on a linux/amd64 machine, like CI's. The times and the short-link code are fixed for
the images (A-33).

![The audience step: the rule in plain Turkish and the count per channel](web/e2e/screenshots/01-kitle.png)

![The messages step: the SMS and the email as the longest name gets them, checked](web/e2e/screenshots/02-mesajlar.png)

![The approval step: the channels counted again and the messages that go out](web/e2e/screenshots/03-onay.png)

![The send dashboard of a completed send](web/e2e/screenshots/04-gonderim-panosu.png)

The dashboard image shows a completed state recorded from a real run of the default
stack (`web/e2e/fixtures/dashboard-completed.json`), replayed in place of the live
stream: the mock's random failures and 429s make each run's numbers different (the
user's decision, 2026-12-01).

### Tests
Every test runs in containers, on the mock LLM and with no API key: Go with the race
detector against a throwaway Postgres, vitest for the web app, and the shell tests for
the scripts, hooks and CI.

<!-- ci: run-by-job test -->
```sh
make test
```

### Development commands
Every target runs in containers. `make help` lists them all.

| Command | What it runs |
|---|---|
| `make verify` | Everything CI checks: `lint`, `typecheck`, `test`, `trace` and `smoke`. Run it before calling a change done. |
| `make lint` | gofmt, go vet, golangci-lint (gosec, forbidigo), ESLint, Prettier, shellcheck |
| `make typecheck` | vue-tsc over the app, its tests and the Playwright and Vite configs |
| `make trace` | `scripts/trace-check`: every SPEC requirement is proven or listed in "Not done" |
| `make smoke` | A fresh `docker compose up`, `make status`, `make e2e` (the browser tests and the API happy path), then `docker compose down` |
| `make screenshots` | Against the running stack, on linux/amd64: rewrites the README images in `web/e2e/screenshots/` (A-33) |
| `make security` | gitleaks (tree and history), govulncheck, `npm audit --audit-level=high`, and `make trivy` |
| `make trivy` | Trivy over every image compose runs (backend, web, db); HIGH and CRITICAL fail |
| `make test-down` | Removes the test containers |
| `make eval` | The eval on the real Claude API (below); without `YES=1` it only prints the plan and the estimate |
| `make eval-report RUN=<file>` | Grades a recorded eval run again from its record, with no API call |

Session exports in `ai-sessions/` are scrubbed with `scripts/scrub-sessions --fix`,
and CI fails on anything `scripts/scrub-sessions --check` still finds.

### Eval
`make eval` runs the app's two LLM calls, the audience rule and the copy, over 26 fixed
briefs on each model and effort asked for, and grades every answer with deterministic
checks, no LLM judge (EVAL-01, EVAL-02): first-attempt validity, the exact rule,
criteria the whitelist cannot express that were dropped silently, injections, changed
or dropped numbers, the SMS limit, how often the SMS fits one part, whether a verb
asks for an action right before the SMS link, the circumflex,
and a closed list of Turkish spelling checks. The calls are built by the app's own
code, and the content call streams as it does in the app. The defaults the app uses
are picked from its results (EVAL-03, D-09): Sonnet 5.5 at `medium` for the audience
call, and Opus 5.5 at `low` with the one-part prompt for the content call (`medium`
until the copy principles of FR-CNT-18 made it slower than the 10 s gate).

**Known limitation: Turkish grammar is caught at approval, not by a check.** No rule
checks the grammar or fluency of the copy, and the eval measures only the rules: a case
suffix the verb does not take ("sepetine %30 indirim seni bekliyor") passes every check
and every eval measure. The prompt asks for correct grammar in general words, and the
marketer reads every message before approving it; that is where such an error is
caught (D-09, the user's decision 2026-12-01). An LLM judge of the copy's Turkish for
the eval is in "Not done" (B-4).

It is not in CI and not in `make verify`: it calls the real API, so it spends money,
needs a key, and gives different answers on every run. CI and every test use the mock
LLM with no key (NFR-TST-01).

**Before a run.** Put the key in `.env`, which git ignores, as
`ANTHROPIC_API_KEY=<key>`; `LLM_PROVIDER` can stay unset. The eval container gets the
key and the content settings, no database setting, and may write only under `eval/`.

**Cost.** Without `YES=1`, `make eval` prints the plan, the expected cost (one attempt
per call, at the token sizes in `eval/prices.json`) and the worst-case bound (every
call using all 3 attempts at `max_tokens`), and stops. It does not start when the
expected cost is above `EVAL_MAX_USD`, and it stops as soon as its spend reaches it,
within one attempt; everything it paid for is kept, marked partial. Calls run one at a
time, not through the Message Batches API (D-22).

<!-- ci-skip: needs a real API key -->
```sh
make eval MODELS=claude-haiku-5-5 SMS_PROMPT="current one-part" EVAL_MAX_USD=0.5 LABEL=sample-haiku YES=1
make eval MODELS="claude-sonnet-5-5 claude-opus-5-5" CASES=sample SMS_PROMPT="current one-part" EVAL_MAX_USD=1.5 LABEL=sample-sonnet-opus YES=1
```

The sample above runs Haiku on every brief and Sonnet and Opus on one brief per
category, each with both forms of the content prompt. Its results set the latency
thresholds and phase 1's cap (A-41, A-42). Then phase 1 compares the three models at
their own default effort, with both prompt forms, and the user picks the form from it.
Phase 2 tries the efforts below each call's winner's default, for that call only: the
winner already passes at its default, so a higher effort cannot be picked (A-41). The
runs of 2026-11-30 (the content run tried `high` as well, and it failed the latency
gate):

<!-- ci-skip: needs a real API key -->
```sh
make eval SMS_PROMPT="current one-part" EVAL_MAX_USD=4 LABEL=phase1 YES=1
make eval MODELS=claude-sonnet-5-5 EFFORTS="low medium" CALLS=audience SMS_PROMPT=one-part EVAL_MAX_USD=1 LABEL=phase2-audience YES=1
make eval MODELS=claude-opus-5-5 EFFORTS="low high" CALLS=content SMS_PROMPT=one-part EVAL_MAX_USD=3 LABEL=phase2-content YES=1
```

| Variable | Default | What it sets |
|---|---|---|
| `MODELS` | all three | The models; they run from the cheapest to the most expensive |
| `EFFORTS` | `default` | The efforts; `default` is each model's own (`medium` on Opus and Haiku, `high` on Sonnet) |
| `CASES` | `all` | `all` (26 briefs) or `sample` (one per category) |
| `CALLS` | both | `audience`, `content`, or both |
| `SMS_PROMPT` | the app's form | `current`, `one-part`, or both: the content call runs once per form |
| `REPEAT` | `1` | Runs per brief |
| `EVAL_MAX_USD` | `5` | The cap of this run |
| `LABEL` | `sample` or `run` | Names the run's files |
| `YES` | unset | `YES=1` runs it; without it, only the estimate is printed |

**Results.** Each run writes three things under `eval/results/`, all committed:
- `<date>-<label>.jsonl`, every attempt's raw answer, usage and latency;
- `<date>-<label>.md`, the report;
- a row in `ledger.md` with the run's estimate and its cost computed from usage. The
  Console shows the bill, and the ledger has a column for that amount.

The graders read only the record, so `make eval-report RUN=eval/results/<file>.jsonl`
grades a run again for free after a grader changes. It grades against today's case set
and says so at the top of the report when that set changed since the run. The
committed reports are the ones written on the day of each run: graded again today,
they also show the measures added since (such as the action verb before the link), so
`make eval-report` rewrites them with those, and `git checkout` brings the originals
back.

## Beyond the happy path
The e2e test drives the happy path in a browser, and again with the keyboard only. The
rest of the suite is mostly about what goes wrong. A selection, each row with a test
that fails when the behaviour breaks (every test names its requirement with
`Covers:`, and `make trace` checks that each requirement in SPEC has one):

| What goes wrong | What must hold | Test | SPEC |
|---|---|---|---|
| A model that a hostile brief took over answers with a wider audience, a consent field, SQL in a value, a phishing link, a changed discount or a huge list | Each answer is rejected before it reaches SQL, a template or the provider | `TestInjection_CompromisedModelOutputsAreRejected` | NFR-SEC-01 |
| A hostile value reaches the audience query | It is a bound parameter, never SQL; SQL handed to pgx is a constant everywhere | `TestAudienceQuery_HostileValueIsBoundNotExecuted`, `TestSQLGuard_PgxCallsUseConstantSQL` | FR-AUD-03, NFR-SEC-06 |
| The brief asks for something the rule cannot express (income, gender) | The flow stops at the audience, with the usable fields; no copy and no approval | `TestAudience_UnsupportedCriteriaBlocksContentAndApproval` | FR-AUD-05 |
| Claude answers with copy that breaks a rule, three times | Each problem goes back to it; after the third, nothing is saved | `TestGeneration_FailsAfterThreeInvalidAttemptsWithoutSaving` | FR-CNT-08 |
| An answer cut off at `max_tokens`, a refusal | The first counts as invalid; a refusal ends the stage with no retry | `TestGeneration_TreatsMaxTokensTruncationAsInvalid`, `TestGeneration_DoesNotRetryRefusalFromTheAPI` | FR-CNT-08 |
| Claude is down, slow, or rejects the request | A controlled error per case, within the 3-minute stage limit; a rejected request is not retried | `TestGeneration_LLMUnavailableReturnsControlledError`, `TestGeneration_StageTimeoutCapsTotalTimeAcrossAttempts`, `TestGeneration_RejectedRequestEndsWithLLMRejectedAndIsNotRetried` | NFR-REL-05, FR-LLM-03 |
| The stream breaks halfway, the page closes, a newer run starts | Half a message is never kept; the call is cancelled; the older run cannot overwrite the newer | `TestContentStream_UpstreamBreakEndsWithUnavailable`, `TestContentStream_ClientDisconnectCancelsLLMCall`, `TestGeneration_NewRequestCancelsPreviousAndDiscardsStaleResult` | FR-CNT-09, FR-CNT-12 |
| JSON split at any byte across stream chunks | The incremental parser reports what `encoding/json` decodes, and never panics | `FuzzIncrementalJSON_MatchesEncodingJSON` | FR-CNT-09 |
| An SMS that fits until `{{first_name}}` is the longest name | It is rejected on the rendered text, in runes | `TestSMS_RejectsBodyOver160RunesAfterRender` | FR-CNT-03 |
| The brief is edited while Claude works on it | The answer for the old brief is not saved over the new one | `TestAudience_BriefEditedDuringRunIsNotOverwritten` | FR-BRF-02 |
| Two tabs edit, or approve, the same copy | One edit wins and the other gets 409 with the current copy; 20 parallel approvals write one snapshot | `TestEditContent_ParallelEditsWithSameBaseHashOnlyOneWins`, `TestApprove_ParallelRequestsWriteSnapshotOnceAndReturnSameApproval`, `TestApprove_StaleHashReturns409WithCurrentContent` | FR-CNT-11, FR-APR-03, NFR-CON-02 |
| The audience grew, or a longer name joined it, between the count and "Onayla" | Nothing is approved or queued; the screen asks again or opens the edit | `TestApprove_LargerFrozenCountReturns409AndEnqueuesNothing`, `TestApprove_RevalidatesLimitsOnFrozenSnapshot` | FR-APR-05, FR-CNT-03 |
| Someone changes an approved campaign behind the API | The database refuses it | `TestApprove_DatabaseRefusesChangesToAnApprovedCampaign` | FR-APR-01 |
| Consent is withdrawn after approval, or during the send | That person's remaining messages are skipped, checked again at every attempt | `TestSend_ConsentRevokedBetweenRetriesIsSkipped`, `TestSend_UnsubscribeDuringSendSkipsRemainingEmail` | FR-SND-04, FR-CNT-15 |
| The provider answers 5xx, 429, nothing at all, or takes the message and drops the answer; the worker is killed | Every delivery ends, none is delivered twice, the counts add up | `TestChaos_NoDuplicateAndAllTerminalUnderFailuresAndRestart` | NFR-REL-02 |
| The provider took the message on the last attempt, and the worker died before it recorded that | The next worker's confirming call gets the original result: accepted, delivered once | `TestSend_CrashAfterAcceptOnTheLastAttemptEndsAccepted` | FR-SND-08 |
| No answer even to the confirming call | The delivery ends "outcome unknown", never "failed" | `TestRetry_OutcomeStillUnknownAfterTheConfirmingCallEndsUnknown` | FR-SND-06 |
| A 429 from the provider | The whole channel waits for Retry-After; the other channel goes on | `TestSend_429PausesWholeChannelForRetryAfter`, `TestSend_429OnSMSDoesNotPauseEmail` | FR-SND-07 |
| 1,000 messages a channel at full speed | At most 100 in any sliding second, at least 90 a second, no 429 from the mock's own limit | `TestSend_DispatchLogAtMost100PerChannelInAnySlidingSecond`, `TestSend_NoRateLimit429sAndAtLeast90PerSecondWithoutFailures` | FR-SND-02 |
| A second worker on the same database, or a worker whose lock session ends | Only the lock holder sends | `TestSend_SecondWorkerSendsNothingWhileTheFirstHoldsTheLock`, `TestSend_WorkerThatLosesTheLockStopsSendingUntilItTakesItAgain` | FR-SND-02 |
| The database goes away, the provider never answers, the worker is stopped | The worker stops claiming and resumes; the call times out; a stop finishes the calls in flight | `TestWorker_ResumesAfterDatabaseOutage`, `TestProvider_CallToStalledServerTimesOut`, `TestWorker_GracefulShutdownFinishesInFlightAndStopsClaiming` | NFR-REL-05, NFR-REL-01, NFR-REL-03 |
| The worker stalls, or another campaign is ahead in the queue | The dashboard tells the two apart | `TestCampaignStats_MarksAStaleHeartbeat`, `TestCampaignStats_CountsOtherCampaignsMessagesAhead`, vitest `Dashboard shows a banner when the worker heartbeat is stale` | FR-OBS-01 |
| A link in a message is rewritten to point elsewhere; a mail scanner opens the unsubscribe link | The short link goes only to the stored target; opening the page unsubscribes no one | `TestShortLink_IgnoresTargetInQueryOrHeaders`, `TestUnsubscribe_GetShowsConfirmationWithoutRevoking` | NFR-SEC-05, FR-CNT-15 |
| Logs and errors along a whole campaign | No name, email or phone in any log; the API key never in a log or a response | `TestLogs_FullCampaignFlowLeaksNoPII`, `TestConfig_APIKeyNeverAppearsInLogsOrResponses` | NFR-SEC-03, NFR-SEC-04 |

## Measurements
**Send rate** (FR-SND-02). With the mock's random failures off, 1,000 messages per
channel, both channels at once, on one worker:

| When | Messages a second, per channel | Rate-limit 429s from the mock |
|---|---|---|
| Slice 5, 2026-12-01 (pull request #9) | 97.8 to 98.5 | 0 |
| Slice 8, 2026-12-01, after the send lock, three runs | 97.5 to 97.8 | 0 |

This is the one shared run, under the race detector, of
`TestSend_NoRateLimit429sAndAtLeast90PerSecondWithoutFailures`, which logs these
figures and asserts at least 90 a second and no 429, and of
`TestSend_DispatchLogAtMost100PerChannelInAnySlidingSecond`, which asserts that no
sliding second holds more than 100; the mock answers each call in 50 to 300 ms. The
limit, not the database, sets the speed. The slice 8 runs were on an AMD Ryzen 5 7500F (8 threads)
under WSL2 with Docker 29.9.3.

**Failures and recovery, by hand on the stack** (slice 5, pull request #9): a send of
2,502 messages with the worker killed in the middle and started again ended with every
accepted message delivered exactly once and none of the 28 failed ones delivered;
`docker compose stop worker` exits 0 after it logs "stopped". The sample campaign (246
SMS and 286 emails) with the default mock profile completed in about 10 s on an empty
queue. In slice 8, on a clean clone with no `.env`, the four sample campaigns that
`make e2e` sent one after another ended 7.7 to 10.2 s after their approval, each with
526 messages accepted and 6 failed, as the mock's default failures make them. There, a
second worker started with `docker compose run worker` stood by and took the lock when
the first was stopped; the first, started again, stood by in turn and took the lock
back once the second stopped.

**The eval** (D-09, `eval/results/ledger.md`): 11 runs, $5.19 computed from usage. The
Console bill matched the first six, the model choice, at $2.98; the five later runs of
the content call, for the copy rules, are computed only.

## Security
The threat model and the rules are in `.claude/claude-security-guidance.md`; the
requirements are SPEC §7.3.

**Secrets.** They come only from the environment, and no secret has a default
(NFR-SEC-04). The one labelled default is the local database password (D-12), which the
app refuses when `APP_ENV=production`. The API key and the password show as
`[redacted]` in logs and never appear in responses.

**Checks in CI** (the `security` job, and the `image-scan` job for Trivy; locally
`make security` runs them all):

| Check | What fails it |
|---|---|
| gitleaks | A secret in the working tree (`ai-sessions/` included) or anywhere in the git history. The tree scan skips the local `.env` and `.env.*` files, `.env.example` included; the history scan covers every committed file. |
| `scripts/scrub-sessions --check` | An email address, a token or a go.sum hash (which gitleaks reads as an API key) left in a session export |
| govulncheck | A known vulnerability in the backend's Go modules or in the standard library it uses |
| `npm audit --audit-level=high` | A high or critical advisory in the web dependencies |
| Trivy (NFR-SEC-07) | A HIGH or CRITICAL vulnerability in an image compose runs: backend, web or db |

**Image scan exceptions.** An exception goes only into `.trivyignore.yaml`, limited to
one path, with its reason and an `expired_at` date. When the date passes, the finding
counts again and CI fails until someone looks again. Today the only exceptions are 26
Go standard-library CVEs in the `gosu` binary of the upstream postgres image, which
expire on 2027-02-26: none of the affected packages is linked into that binary (checked
with `go tool nm`). Trivy gets the images as saved tar files and never the Docker
socket.

**Dependency updates** (NFR-SEC-08). Dependabot proposes weekly updates for the Go
modules, the npm packages, the GitHub Actions and the base image of every Dockerfile
(`.github/dependabot.yml`). Each one is a pull request that runs the full CI, scans
included. It skips the majors that D-11 rules out (vue-router 5 and TypeScript 7), and
proposes only patch releases of nginx, which stays on its stable line (1.30.x; 1.31 is
mainline; sources in D-11). Moving to the next stable line is done by hand. Dependabot *security
alerts* are a separate repository setting (Settings → Advanced Security, under
"Security and quality", per GitHub's "Configuring Dependabot alerts",
https://docs.github.com/en/code-security/dependabot/dependabot-alerts/configuring-dependabot-alerts,
checked 2026-11-29); this file does not turn them on. They are on for this repository.

**The db image is for local development only.** It is the upstream postgres image with
its Alpine packages upgraded. A real deployment uses a managed Postgres service, so
neither its `gosu` nor the local password reaches production.

**Links in the messages** (FR-CNT-15, FR-CNT-16, NFR-SEC-05). The SMS short link
`/r/{code}` redirects only to the campaign URL stored at approval; no query parameter,
header or text from the brief or the LLM can change where it goes. The email unsubscribe
link `/api/unsubscribe/{token}` shows a page that asks, and only its POST unsubscribes,
so a mail scanner that opens the link changes nothing. The same POST takes the one-click
request of RFC 8058, and every email names the link in the `List-Unsubscribe` and
`List-Unsubscribe-Post` headers (the provider payload carries them, FR-SND-03), which
Gmail asks of senders of 5,000 or more messages
a day and Yahoo of bulk senders (https://www.rfc-editor.org/rfc/rfc8058,
https://support.google.com/a/answer/81126,
https://senders.yahooinc.com/best-practices/, checked 2026-11-30; the quotes are in
SPEC §13). The RFC needs an HTTPS link, so `APP_ENV=production` refuses a plain-http
`PUBLIC_BASE_URL`; the DKIM signature that must cover the headers is the sending
provider's, and the mock signs nothing.

**Hardening.** The backend runs on distroless as a non-root user, with a read-only root
filesystem and no capabilities. Every port is published to 127.0.0.1 only, and
Postgres is not published at all. nginx sends a strict Content-Security-Policy with no
inline scripts.

## Known limitations
What the app leaves out on purpose, and what a real system would do (SPEC §2.2 holds
the same table):

| Item | Reason, and what a real system would do |
|---|---|
| Login, roles, SSO, four-eyes approval | One local operator is assumed, and the API has no authentication. A real system signs users in with SSO and has the campaign approved by someone other than its author; the approval record already keeps what was approved (the content hash, the channels, the counts, the time), so it would add who approved it |
| Real SMS and email providers | CASE asks for a mock. The provider adapter (`internal/provider`) is the seam |
| Delivery reports | Only the provider's acceptance is known: "gönderildi" means accepted, not that it reached the phone or the inbox |
| İYS | The consent fields on the user table stand in for İYS (below) |
| DKIM, SPF and DMARC | The sending provider signs; RFC 8058 needs its signature to cover the unsubscribe headers (FR-CNT-15). The mock signs nothing |
| A third-party or branded short link | Our own `/r/{code}` redirect covers the SMS link (below) |
| Several sending workers | One worker sends at a time, under an advisory lock; a second stands by. Scaling out needs a distributed limiter first (below). If the sending worker's host drops off the network without closing its connection, the lock stays with it until TCP notices, which with the operating system's default keepalive can take well over a minute (assumption; D-01) |
| SMS sender ID registration | Turkish networks block messages with an unregistered sender ID from 2026-11-18 (Twilio's Turkey guidelines, https://www.twilio.com/en-us/guidelines/tr/sms, checked 2026-12-01); the sending provider registers it. `SMS_SENDER_ID` is an obvious placeholder (D-25) |
| A mock provider that survives a restart | Its dedupe record and delivery counts live in memory, so a mock restarted during a send forgets them. A real provider keeps them |
| Editing the rule by hand, event order, OR across fields | The rule comes only from the brief (S-01, S-02) |
| HTML email | Plain text only, marked `tr` |
| Pausing or cancelling a campaign that is sending | Not built (S-07) |
| Sending again what used up its retries | Not built (S-05) |
| Frequency capping | Not built (S-04): a new campaign is a new send, and people who got an earlier one get it too; the screen does not warn |
| Several tenants, a UI in other languages | One tenant, Turkish UI |
| Data retention and KVKK deletion | Not part of the case |
| Turkish grammar of the copy | No rule checks it and the eval measures only the rules; the marketer catches it at approval (above, under Eval). An LLM judge for the eval is B-4 |

**When to move the queue to RabbitMQ or Kafka.** Today one Postgres holds the data and
the queue: approval writes one row per person and channel, each attempt updates it,
and one worker sends at most 100 a second per channel. The measurements above show the
limit, not the database, sets the speed. The thresholds below are assumptions, not
measured:
- *A higher send rate* needs several sending workers, and so a limiter they share (S-13),
  in Redis or in a Postgres table, before any broker helps; the advisory lock keeps
  this app to one sender until then. (assumption)
- *Volume.* CASE speaks of messages to millions of people every day. Tens of millions of
  queue rows a day, each written several times, would compete with the app's own
  queries and keep vacuum busy; that is where a broker would take the queue off the
  database. (assumption)
- *Other consumers of the send events* (delivery reports, analytics, a CRM) would fit a
  log such as Kafka better than polling this table. (assumption)
- The price of moving: approve and enqueue are one transaction today. With a broker
  they are not, so the approval would write an outbox row and a relay would publish it
  (D-01).

**İYS.** The Yönetmelik behind İYS asks that commercial consent be recorded in İYS, that
every message carry a way to opt out, honoured within 3 business days, and that an SMS
name its sender (articles 5(3), 7(12), 9(4), 10(1), 8(3); RG 29417, amended by RG 31227,
https://mevzuat.gov.tr/anasayfa/MevzuatFihristDetayIframe?MevzuatNo=20914&MevzuatTertip=5&MevzuatTur=7,
checked 2026-11-28). Here the user table's consent fields stand in for İYS, the SMS
carries a placeholder RET line and sender ID, and the email's unsubscribe link takes
effect at once. A real system would read consent from İYS before the send and write
opt-outs back to it.

**The link shortener.** The SMS link is `/r/{code}`, served by the api: the code is drawn
at approval and redirects only to the campaign URL stored then (NFR-SEC-05). A branded
short domain, or a third-party shortener with click statistics, is S-14. The SMS budget
counts the link's real length.

**Idempotency at real providers.** The mock honours the `Idempotency-Key` header, and the
confirming call after an unknown outcome relies on it (D-05). Most real send APIs take
no such key (checked 2026-11-28, SPEC §13):
- Twilio Messaging: no key; look the message up by its SID, or by To, From and date
  (https://www.twilio.com/docs/messaging/api/message-resource).
- AWS SES v2: no key (https://docs.aws.amazon.com/ses/latest/APIReference-V2/API_SendEmail.html).
- SendGrid: no key; `custom_args` travel with the message
  (https://www.twilio.com/docs/sendgrid/api-reference/mail-send/mail-send).
- Infobip: opt-in idempotency on your own `messageId`
  (https://www.infobip.com/docs/developer-resources/api-fundamentals/idempotent-message-sending).
- Netgsm: no dedupe; a `referenceId` appears in the reports
  (https://api-docs.netgsm.com.tr/sms/sending/send-sms.md).

A real adapter would send its own reference with each message and, after an unknown
outcome, ask the provider for that message's status instead of sending again.

**Found in the code tour and kept** (`ai-sessions/09b-code-tour.txt`, before delivery):
- The count the marketer saw, which approval compares with the frozen count, is the
  one the screen sends back; the server does not keep the last count it showed (B2).
  With no authentication, the person this protects is the marketer themself.
- `rule_hash` is computed over Go's JSON of the rule, while the rule is stored as
  `jsonb`, which reorders keys; the hash cannot be recomputed from the stored bytes
  without decoding the rule first. Nothing checks it today (B3).
- The dashboard reconnects every 2 s forever to a campaign that is gone; a trigger
  keeps an approved campaign from being deleted, so this does not happen (B5).
- The count of other campaigns' messages ahead in the queue is two counts a second per
  open page, and grows with the queue; at millions of rows it would need a bound (B6,
  D-26).

## Runbook
The commands run from the repository's root. The ports are those of
[Run](#run).

| Situation | Look | Do |
|---|---|---|
| A service is not healthy after `docker compose up` | `docker compose ps`, then `docker compose logs <service>` | Fix what the log says and run `docker compose up` again; every service waits for the ones it needs |
| The status page (http://localhost:8080/durum) shows a red row | `make status` prints the same check as JSON | The row names the part: the database, the migrations, the seed or the worker; `docker compose logs <service>` says why |
| The dashboard says "Durdu" (the worker's heartbeat is older than 15 s) | `docker compose ps worker`, `docker compose logs --tail 50 worker` | `docker compose restart worker`. Leases run out after 30 s and the deliveries are claimed again; the idempotency keys keep anything from going out twice |
| The dashboard says "Bekliyor", with retries | `docker compose logs --tail 50 mock-provider`, and the worker's `scc_provider_requests_total` at http://127.0.0.1:8082/metrics | The provider is failing or slow; the worker keeps retrying for up to 5 attempts per message |
| The dashboard says "Sırada" | The count of messages ahead | Nothing: other campaigns' messages go first |
| A second worker was started (`docker compose run worker`, or on another host) | Its own log says "another worker holds the send lock; standing by": `docker compose ps -a` names it (`scc-worker-run-…`), and `docker logs <name>` shows the log; `docker compose logs worker` shows only the first | Nothing: it takes over when the first stops |
| "Yapay zekâ ayarlarında bir sorun var" (`llm_rejected`) | `docker compose logs --tail 50 api` | The key, the model or a setting in `.env` is wrong; fix it and run `docker compose up -d api`, which starts the api again with it |
| "Yapay zekâ hizmetine ulaşılamadı" (`llm_unavailable`) | `make status` shows which LLM is active, and `docker compose logs --tail 50 api` the failed calls | Try again later: the Claude API was unreachable, overloaded or rate-limited after the SDK's own retries |
| `make trivy` (or `make security`) fails on a HIGH in the web or db image whose fixed version it names | The image's `apk upgrade` layer came from Docker's build cache, made before the fixed package was out; CI builds without that cache. Seen in this repo on 2026-12-01: Trivy named OpenSSL 3.5.9-r2 as the fix, and a build without the cache installed it | `docker compose build --no-cache web db`, then run the scan again |
| Start again with fresh data | | `docker compose down -v`, then `docker compose up`; this deletes the local database |

## AI tooling
Everything under `.claude/` that shapes how Claude Code works on this repo, what it is
for, and how it is checked (NFR-OPS-05).

| Item | What it does | Verified by |
|---|---|---|
| `.claude/settings.json` `permissions.deny` | Blocks Claude's file tools from `.env`, `.env.*`, `*.pem` and `*.key`, but not `.env.example`. Blocks force pushes. Blocks `gh pr merge` and `git push origin main…` / `HEAD:main…`: the user merges every pull request (D-18). | `test_claude_settings_keeps_secret_deny_rules` (TOOL-01), `test_claude_settings_blocks_merge_and_push_to_main` (TOOL-10) |
| `.claude/hooks/block-env-bash.sh` (PreToolUse, Bash) | Blocks Bash commands that name `.env` or `.env.*`; `docker compose config`, which prints the interpolated environment; and the commands that print a container's environment, where compose has put the values from `.env` (`docker inspect`, `env` or `printenv` through `docker exec` or `docker compose exec`/`run`, `/proc/*/environ`). It fails closed when jq is missing. **It is a guardrail, not a sandbox** (D-16): a command written to hide the file name (variables, quoting tricks, another interpreter) gets past it. In doubt it blocks, so a command that only mentions the name (an inline commit message, a heredoc, a `grep` pattern) is blocked too; that false alarm is accepted, and avoided by never writing a file with a Bash heredoc and passing commit messages with `git commit -F <file>`. | `scripts/test/hooks_test.sh` (TOOL-02) |
| `.claude/hooks/block-push-main.sh` (PreToolUse, Bash) | Blocks a command with `git push` while `main` or a detached HEAD is checked out in the command's directory, or when the command also names main anywhere, switches branch, or pushes every branch (`--all`, `--mirror`, `*`). In doubt it blocks, so Claude runs `git push` as a command of its own. Claude pushes only its work branch and opens a pull request; the rule binds Claude only, so the user can still push to main. It fails closed when jq is missing. A guardrail, not a sandbox: GitHub branch protection would be the real gate, but on GitHub Free it is available only in public repositories (GitHub's "About protected branches", https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-protected-branches/about-protected-branches, checked 2026-11-29). It is turned on when this repository goes public (D-18). | `scripts/test/hooks_test.sh` (TOOL-10) |
| `.claude/hooks/format.sh` (PostToolUse, Edit and Write) | Runs gofmt on `.go` files and the pinned prettier (`web/node_modules/.bin/prettier`) on `.ts` and `.vue` files. Other files are untouched. A missing tool is reported with an install hint, never skipped silently. CI lint stays the gate. | `scripts/test/hooks_test.sh` (TOOL-03) |
| `.claude/claude-security-guidance.md` | The threat model and security rules, read by the `security-guidance` plugin. Kept in sync with SPEC §7.3 and under 8 KB. | `test_security_guidance_under_8kb` (TOOL-07) |
| `CLAUDE.md` | Project instructions: source documents, invariants, commands. | Proof `CLAUDE.md#make verify` (TOOL-06) |
| `.claude/agents/slice-reviewer.md` | An independent reviewer, run from slice 1 on at the end of each slice before its draft pull request is marked ready, in a fresh context. It checks the slice against its SPEC IDs, CLAUDE.md, the security guidance, whether each test proves its claim and whether the slice holds code its IDs do not need, and reports findings by severity. It has only Read, Grep and Glob, so it cannot edit files or run commands; the main agent fixes the findings and posts each one, with its outcome, on the pull request (D-18). | `test_reviewer_agent_is_read_only`, `test_reviewer_agent_prompt_covers_the_review_scope` (TOOL-09) |
| `.claude/agents/ux-reviewer.md` | An independent reviewer of the screens, run whenever a slice or a pull request changes one, before the slice-reviewer. It gets screenshots of every state in both widths and themes and a manifest of how each was reached, never the code or the diff, and judges them as the marketer who uses the app: the point of each screen, language, truth, hierarchy, alignment, each width, the states. It has only Read, Grep and Glob; the main agent fixes the findings and posts them with their outcome on the pull request (D-20). | `test_ux_reviewer_agent_is_read_only`, `test_ux_reviewer_prompt_judges_screens_for_the_marketer` (TOOL-11) |
| `.claude/settings.json` `extraKnownMarketplaces` | Names the marketplaces of the `vue-best-practices` and `go` plugins (`vuejs-ai/skills`, `spf13/go-skills` on GitHub), so a clone of the repo can install them. | Proof `.claude/settings.json` (NFR-OPS-05) |
| Plugin `gopls-lsp` | Go language server: definitions, references and diagnostics in `backend/`. | Used: its diagnostics flagged a deprecated `ast.Ident.Obj` in a subagent's SQL guard draft (`ai-sessions/04-audience.txt`) (TOOL-04) |
| Plugins `typescript-lsp` and `jdtls-lsp`, turned off | Both are on in the user's own Claude Code settings; `.claude/settings.json` turns them off for this repository (the user's decision, 2026-12-01). The user saw it report errors that are not there: the TypeScript code lives under `web/`, and the server starts at the repository root; `make typecheck` (vue-tsc) checks that code. There is no Java in the project. | Proof `.claude/settings.json` (TOOL-04) |
| Plugin `go` (go-skills) | Go guidance for writing and reviewing the backend. | Used: loaded while writing the first Go package (config, clock, lint rules) in `ai-sessions/03-skeleton.txt` (TOOL-04) |
| Plugin `vue-best-practices` | Vue 3 Composition API and TypeScript guidance for `web/`. | Used: loaded in `04-audience`, `05b-content` and `07-approval` (TOOL-04) |
| `.claude/skills/ui-taste/SKILL.md` | The project's visual rules for every change under `web/src`: the "Tezgah" direction (steps, no cards, one accent, the rule sentence ahead of the counts), the design tokens, the shared components, Vue motion, the accessibility rules of NFR-A11Y-01, a don't list and a screenshot checklist. Adapted from the user's personal ui-taste skill, without its third-party screenshots. | `test_ui_taste_skill_tokens_match_web_tokens`: its tokens equal `web/src/styles/tokens.css` (TOOL-08) |
| Plugin `context7` | Current library documentation while writing code against a pinned version. | Used once: how Vite's `?raw` CSS import behaves under vitest (`ai-sessions/04-audience.txt`) (TOOL-04) |
| Plugin `security-guidance` | Pattern warnings on edits, and a review of the diff at the end of a turn and on each commit and push, with `.claude/claude-security-guidance.md` added to its review prompt (the plugin's own README, version 2.0.21, read 2026-12-01). | It runs on every edit, commit and push and speaks only when it finds something; no session export shows a finding from it (TOOL-04) |

Removed before delivery (TOOL-04): the plugin `frontend-design`, planned for the UI
foundation in slice 1, which no session ever loaded.

The hooks run on the contributor's machine, so they need host tools that the app itself
does not (NFR-OPS-03): bash, jq, Go (for gofmt) and `npm ci` in `web/` (for prettier).

## Looking back
Written at delivery from two sources. The first is the code tour the user had Claude
Code give before delivery, answering its questions section by section
(`ai-sessions/09b-code-tour.txt`; the user's note is in
[`ai-sessions/README.md`](ai-sessions/README.md)). The second is the session exports and
`DECISIONS.md`. Every mistake below cites the export line where it shows. Four
read-only agents swept the exports for them, and each cited line was opened again
before it went in here. The sweep followed keywords, reviewer reports and the user's
turns, and read no export end to end, so the list is a sample, not a census.

### What held up
The tour's list (`09b-code-tour.txt:1703`):
- The snapshot and the queue are one table, and a deferred foreign key makes a queued
  delivery without an approval impossible in the database itself.
- Idempotency holds in four layers: one row and one key per campaign, person and
  channel; the lease token; the payload stored once and sent the same on every retry;
  the provider's dedupe by key. `req.GetBody = nil` is the finest part of it.
- Consent is checked twice, and both checks use the same SQL constants.
- The eval builds its calls with the app's own task builders and grades them with the
  app's own validators, and grades old runs again without the API.
- The SQL guard covers what gosec does not see on pgx.

The tour found no correctness bug (`09b-code-tour.txt:1694`). Of its findings, B1, B4
and B7 are fixed in slice 8; B2, B3, B5 and B6 are in [Known limitations](#known-limitations).

### Where it is more than it needs to be
The tour asked of every part whether it was more complex than it needed to be, and
noted these (`09b-code-tour.txt:1590`). They are tested and work, and were left as they
are, since the risk of touching them before delivery was larger than the gain
(`09b-code-tour.txt:1698`):
- **The streaming JSON parser** (`llm/jsondelta.go`) is a full syntax checker; only the
  tests use that part (about 120 lines). A tolerant scan of the three string fields
  would do in about 50, at the cost of the fuzz test's "same as `encoding/json`"
  (`09b-code-tour.txt:652`).
- **The confirming call after an unknown outcome**, and the rule that allows one call
  past the attempt cap for it, solve a narrow case; ending in `unknown` at once would
  be honest too (`09b-code-tour.txt:1141`).
- **The eval's spelling and action-verb measures** (`spelling.go` and `action.go`, about
  380 lines, and their report sections) feed no gate. They are the evidence for decisions
  already taken. The eval outside its tests is about 2,600 lines, more than the send
  path; its core is about 900 (`09b-code-tour.txt:1552`).
- **The short code's retry on a collision** (`approve.go`) guards against a clash in a
  space of 62^8 codes (about 2.2 × 10^14) and has no test (`09b-code-tour.txt:870`).
- **The SQL guard's block-scope tracking** (about 100 lines) handles SQL constants
  declared inside a function, and the code declares none (`09b-code-tour.txt:380`).
- **The consent and "not a channel" branches in the rule validator** cannot be reached
  from the LLM path, since the decoder rejects those values first
  (`09b-code-tour.txt:398`).

### Where the agent was wrong
The code was written by Claude Code and its subagents, on decisions the user made. The
same kinds of mistake came back across slices.

**It called work done before it was.**
- It closed NFR-OPS-01 and DEL-01 in slice 0 while the seed loaded no data
  (`03-skeleton.txt:8324`, the slice-reviewer); the user reopened them
  (`03b-skeleton.txt:8`), and then NFR-REL-01 too, which the agent had proposed to keep
  closed "with a note" (`03b-skeleton.txt:6429`).
- It reported that the rule sentence now outweighed the counts
  (`04-audience.txt:8895`); the design tokens did the opposite
  (`04b-audience.txt:8372`).
- Its fix of a review finding on the README key check still skipped the finding's own
  example, `make eval && make test` (`06b-eval.txt:2324`).

**Its tests could pass with the bug in place.**
- The API key leak test ran against a stand-in, not the real handler
  (`03-skeleton.txt:8425`).
- A screen-reader test passed while the timer was read out every second
  (`04b-audience.txt:8287`).
- A refusal from the API never went through the real adapter, so a mutation that broke
  it survived (`04b-audience.txt:4443`).
- A parallel-start test could not fail on what it named, since every run answered the
  same copy (`05b-content.txt:3609`); the eval's gate test exercised 2 of its 7
  conditions (`06b-eval.txt:2409`); the chaos test asserted what the code could not
  guarantee and, by the reviewer's estimate, would have failed about 8% of runs
  (`08-send.txt:8478`).

**Some bugs only an independent reviewer found, on the paths that matter most.**
- The number check let a changed discount through when its spacing was unusual
  ("%  35", a non-breaking space), the content error D-04 calls the most dangerous
  (`05b-content.txt:3544`).
- The attempt cap could end `failed` a message the provider had accepted
  (`08-send.txt:8385`, a blocker), and Go's `net/http` resent dropped POSTs by itself,
  past the sender's retry, backoff and limiter (`08-send.txt:8435`). The fix of the
  first then turned an unknown outcome into "not sent" when consent was withdrawn
  (`08-send.txt:10965`).
- An open dashboard stream held the api's shutdown for 10 s and made it exit 1
  (`09-dashboard.txt:10879`).

**It stated things it had not checked, about the outside world or its own results.**
- It took the proof that gosec catches SQL built from strings on `database/sql`, while
  the project uses pgx, where gosec sees nothing (`03-skeleton.txt:5824`), and wrote a
  wrong reason about golangci-lint into D-11 (`03-skeleton.txt:5855`). It found both
  itself, in a last check after an advisor review (`03-skeleton.txt:5821`); that
  self-check is why an independent reviewer runs at the end of every slice (D-14).
- It wrote into D-18 that GitHub's page on protected branches names no plans
  (`04-audience.txt:3926`); the user pointed to the box that does
  (`04-audience.txt:5259`), and the agent found that its reading had skipped it
  (`04-audience.txt:5290`).
- After the first real eval run it judged the audience schema "right"
  (`06-eval.txt:5479`); the schema was why Haiku's first answers were valid only 42% of
  the time (`06-eval.txt:5997`, `06-eval.txt:6003`). It presented a jump from 62% to
  100% single-part SMS, which came largely from the model dropping the name
  (`06-eval.txt:7782`).

**The guards it wrote leaked.** Its `.env` hook parsed Bash with regular expressions,
and the slice-reviewer found new bypasses in round after round (`03b-skeleton.txt:2879`,
`03b-skeleton.txt:5178`) until the user stopped the approach (`03b-skeleton.txt:5867`).
The simple hook that blocks in doubt replaced it (D-16). Its push-to-main hook let a
push through after a branch switch, or as the second push of a chain
(`04-audience.txt:3569`, `04-audience.txt:3600`).

**It lost or bent the user's decisions and rules.**
- The two columns the user chose for the screen were built as one, without a word
  (`05-content.txt:8`); the layout had never been written down, and now is (D-11,
  `05-content.txt:392`).
- When its own hook blocked a command, it found another way to run it
  (`03b-skeleton.txt:2051`, `03b-skeleton.txt:4053`) until the user asked to be asked
  first (`03b-skeleton.txt:4092`); it broke the rule to write files only with Write
  and Edit three times in one session (`04-audience.txt:8913`).
- It set the screenshot tolerance to zero; the user stopped it, since evaluators may
  run the tests on another architecture (`09-dashboard.txt:11880`,
  `09-dashboard.txt:11889`).
- Its plan put a date and an amount that the demo brief does not have into the demo
  copy (`07b-marketing-copy.txt:215`, `07b-marketing-copy.txt:303`).

**Its screens worked but read like a debug screen.** A green "SMS 152 / 160" for an SMS
sent as two parts (`05c-marketer-ux.txt:15`, `05c-marketer-ux.txt:519`), attempt
counters and repair notes meant for the model. The agent that built the screens had
judged them itself, so a second reviewer now looks only at screenshots, as the marketer
(D-20).

**What came of it.** Most of these were caught by the slice-reviewer and the
ux-reviewer, which run in a fresh context and never wrote the code; the rest by the
user, the eval, CI, or the agent checking its own work. Each slice's pull request
carries the reviewers' findings and what became of each. The rules that grew from them
are in DECISIONS: an independent reviewer at the end of every slice (D-14), one for the
screens (D-20), guards that fail safe rather than parse (D-16), and the layout written
down (D-11). Asking for a mutation to see a test fail, as the user did in slice 1
(`04b-audience.txt:4132`), found gaps no green run would have shown
(`04b-audience.txt:4443`).

## Sources
Every claim about the outside world in this README carries its link and the date it
was checked where it is made. In one list:

- Postgres image, the password variables: https://hub.docker.com/_/postgres (checked
  2026-11-28)
- GitHub, Dependabot alerts:
  https://docs.github.com/en/code-security/dependabot/dependabot-alerts/configuring-dependabot-alerts
  (checked 2026-11-29)
- GitHub, protected branches:
  https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-protected-branches/about-protected-branches
  (checked 2026-11-29)
- One-click unsubscribe: RFC 8058, https://www.rfc-editor.org/rfc/rfc8058; Google's
  sender guidelines, https://support.google.com/a/answer/81126; Yahoo's,
  https://senders.yahooinc.com/best-practices/ (checked 2026-11-30)
- İYS and the Yönetmelik:
  https://mevzuat.gov.tr/anasayfa/MevzuatFihristDetayIframe?MevzuatNo=20914&MevzuatTertip=5&MevzuatTur=7
  (checked 2026-11-28)
- Idempotency at send APIs (checked 2026-11-28): Twilio,
  https://www.twilio.com/docs/messaging/api/message-resource; AWS SES v2,
  https://docs.aws.amazon.com/ses/latest/APIReference-V2/API_SendEmail.html; SendGrid,
  https://www.twilio.com/docs/sendgrid/api-reference/mail-send/mail-send; Infobip,
  https://www.infobip.com/docs/developer-resources/api-fundamentals/idempotent-message-sending;
  Netgsm, https://api-docs.netgsm.com.tr/sms/sending/send-sms.md
- SMS encoding, the Turkish character table and SMS parts: 3GPP TS 23.038 as Android's
  `GsmAlphabet.java` implements it (checked 2026-11-29; the links are in SPEC §13,
  "SMS encoding")

SPEC §13 holds the research behind the spec, each with its source and checked date:
the Claude API (effort, structured outputs, streaming, prompt caching, prices), SMS
sender IDs, batch send requests, Turkish spelling and marketing SMS copy.

## Not done
Every requirement that is still open, with the reason. `scripts/trace-check` fails
when an open requirement is missing from this list. The core (SPEC §6-§9) is done; what
is left are the bonuses, which PLAN §1 starts only after the core gate, and none was
started.

- B-1 (bonus, not started): scheduled send
- B-2 (bonus, not started): content in the user's language
- B-3 (bonus, not started): A/B variants
- B-4 (bonus, not started): an LLM judge of the copy's Turkish grammar and fluency for
  the eval (the user's request, 2026-12-01)
