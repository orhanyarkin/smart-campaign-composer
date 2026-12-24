# Smart Campaign Composer

A marketer writes a campaign brief in plain language. Claude turns it into an audience
rule and SMS/email copy, a human approves it, and the messages go through a queue to a
mock provider while a dashboard shows live status. Vue frontend, Go backend; everything
runs in Docker.

![The app on the real Claude API: the sample brief typed in, the audience drawn and counted, the SMS and the email streaming in and checked, the approval, and the live dashboard of the send](docs/media/demo.gif)

Recorded with Playwright from the running stack on the real Claude API, in real time and in the dark theme; the send goes to the mock provider. The recorder's code is in commit [249b183](https://github.com/orhanyarkin/smart-campaign-composer/commit/249b183), removed again in [1ef2ce1](https://github.com/orhanyarkin/smart-campaign-composer/commit/1ef2ce1), and the session that made it is [`ai-sessions/11c-demo-gif`](ai-sessions/11c-demo-gif.txt) (D-30).

> **Status:** the core is done: slices 0-8 (slice 6 was merged into slice 5). A brief
> becomes a validated audience rule, counted per channel on 5,000 seeded users, and
> then an SMS and an email that stream onto the screen field by field and pass the
> backend's checks before approval opens. The eval compared the three Claude models on
> 26 briefs and chose the models in D-09. Once approved, the messages go through the
> queue to the mock provider, with its failures, and the send step is a live
> dashboard. Of the CASE's bonuses the CI pipeline and the scheduled send are done;
> "Not done" at the end lists the other two, and one idea of the user's own.

- Requirements: [`docs/SPEC.md`](docs/SPEC.md) (the case brief is
  [`docs/CASE.md`](docs/CASE.md)); decisions: [`DECISIONS.md`](DECISIONS.md);
  delivery order: [`docs/PLAN.md`](docs/PLAN.md)
- The Claude Code sessions that built it: [`ai-sessions/`](ai-sessions/README.md)
- New to the code: [the developer guide](docs/DEVELOPING.md), with the editor setup,
  the map of the packages, how to add a segment field or an endpoint, and how to run
  one test
- The long forms of this page's sections: [how the app works](docs/WALKTHROUGH.md),
  [the eval](docs/EVAL.md), [measurements](docs/MEASUREMENTS.md),
  [security](docs/SECURITY.md), [known limitations](docs/LIMITATIONS.md),
  [looking back](docs/LOOKING-BACK.md), [sources](docs/SOURCES.md)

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

In short ([the long form](docs/WALKTHROUGH.md#architecture)): seven compose services,
all from this repo. Claude's rule and copy are JSON the backend validates before
anything uses them, with up to 3 attempts (D-03); the rule compiles to fixed SQL with
bound values, and consent is added by code (D-02). Approval is one transaction that
writes the queue itself, one `deliveries` row per person and channel (D-01, D-06,
D-07). One worker sends at a time, under an advisory lock, at most 100 a second per
channel, each message with an idempotency key (D-05, D-24); the dashboard is an event
stream (D-26). Tests run on the mock LLM and the mock provider, with no key (D-10).

## How the case is met
Each item of `docs/CASE.md`, and what the app does for it (SPEC §14 maps each to its
requirement IDs):

| CASE item | What the app does |
|---|---|
| Vue.js, Go, Claude API | Vue 3 with Vite and TypeScript; one Go module; Claude through the official SDK, with structured output and streaming |
| 1. The audience is drawn | Claude turns the brief into a rule; the screen shows it as one plain Turkish sentence and counts the people per channel |
| 2. The messages stream in | The SMS and the email fill the screen field by field, and become usable only once the backend has checked them |
| 3. A human approves | Preview as the longest name and a nameless recipient get it, edit in place, approve by content hash in one transaction; nothing is sent without it |
| 4. Sent through a queue to a mock provider | A Postgres queue (`SKIP LOCKED`, leases), one request per message to our own mock provider |
| 5. Watched live | The send step is a live dashboard over an event stream, which tells a stalled worker from a queue that waits |
| The rule is validated, never run as SQL | Whitelisted fields and operators, compiled to fixed SQL with bound values; a test fails on SQL handed to the database that is not a constant, outside three named functions |
| No message without consent | Consent is added by code to the count and to the frozen audience, and read again before every attempt |
| SMS 160, email subject 80 | Counted in runes after `{{first_name}}` is rendered with the audience's longest name, footer and link included, and again on the frozen audience at approval |
| `{{first_name}}` | `{{first_name}}` and `{{campaign_url}}`; someone without a name gets the copy without the form of address |
| Async queue, at most 100 a second per channel | A limiter per channel and one sending worker at a time: 97.5 to 97.8 a second, never more than 100 in a sliding second |
| The same message never twice; a retry strategy | One idempotency key per person and channel, the payload stored once, retries with backoff and jitter, a 429 that pauses the channel, a confirming call after an unknown outcome |
| Live status, metrics and health endpoints | The dashboard; `/healthz`, `/readyz` and `/metrics` on the api, the worker and the mock provider |
| Claude's output is JSON, checked in the backend | Structured output, decoded strictly and validated; the problems go back to Claude for up to 3 attempts, and unchecked output is never used |
| Tests without a real key, on a mock LLM | Every test and every CI job run on the mock LLM; a demo LLM runs the app without a key |
| The key from `.env`, a `.env.example` | `ANTHROPIC_API_KEY` from `.env`; `.env.example` lists every setting, and a test checks that both agree |
| A seed of a few thousand users | 5,000 deterministic users with names, contacts, cities, consents and shopping events |
| A mock provider with errors, latency and 429 | Random 5xx, slow and dropped answers, its own rate limit with 429, and dedupe by key |
| `docker compose up`, `make test` | One command each, with no `.env`; CI runs this README's commands on a fresh checkout |
| `README.md`, `DECISIONS.md`, `ai-sessions/` | This page; 30 decisions with their options and costs; every session, scrubbed |
| Scope note: say what is not done | [Not done](#not-done) |
| Bonus: CI pipeline | Done: six GitHub Actions jobs on every pull request |
| Bonus: scheduled send | Done: on approval the marketer picks "Hemen" or a date and time in Türkiye time, 5 minutes to 7 days ahead; the audience freezes at approval and consent is checked again at send; the time lives in the queue, so a restarted worker still sends on time; the dashboard shows when it starts, says when it is late, and cancels it until the first message is taken (D-29) |
| Bonus: A/B variants, content in the user's language | Not started ([Not done](#not-done)) |
| Beyond the case | The legal footer, one-click unsubscribe and an SMS short link; SMS parts counted with the Turkish table; an eval that chose the models; light and dark themes and keyboard use; every change through a pull request the user merges, with a reviewer agent for each slice and one for each screen change |

## Setup
You need Docker (with compose v2), make and git. Running and testing the app needs
nothing else on the host: every build and test runs in containers. CI runs every `sh`
block below, in order, on a fresh checkout (`scripts/readme-commands`). Four blocks
are not run there: `git clone`, because CI is already a checkout; `make test`, which
the CI `test` job already runs on the same checkout, with its Go caches warm, so the
README run leaves it to that job instead of running it twice (D-17); and the two
`make eval` blocks, which need a real API key and spend money.

Two repo scripts run on the host instead, because they drive Docker or rewrite files in
the repo: `scripts/readme-commands` needs bash and jq, and `scripts/scrub-sessions`
needs bash and perl. Contributors and CI use them; running the app does not.

The repository is meant to run the same on Linux, macOS and Windows (NFR-OPS-08). It
was built and is tested on Linux, under WSL 2 on Windows and in CI, and the user has
run it on macOS:
- **macOS:** on a MacBook with Apple Silicon and GNU make 3.81, `docker compose up`,
  `make status`, `make e2e` (9 of 9), `make test` and `make help` passed (the user,
  2026-12-02). Each base image is also built for linux/arm64 (the registries, checked
  2026-12-24), so the images run natively. The other targets were not run there: that
  they use nothing newer than make 3.81 is read from the Makefile.
- **Windows:** run the commands in WSL 2, with Docker Desktop's WSL integration on. A
  clone made with Git for Windows works too: `.gitattributes` keeps every text file
  LF, whatever `core.autocrlf` says (a test clones the way Git for Windows does). A
  clone made before that file existed has CRLF scripts, and `make test` fails on them.
  Clone it again.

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
hatırlatması gönder." The steps follow ([the long form](docs/WALKTHROUGH.md)): Kitle
shows the rule as one plain Turkish sentence and the count per channel; Mesajlar
streams the SMS and the email in, checked by the backend before approval opens; Onay
lets the marketer edit, then counts again and freezes the audience into the queue;
Gönderim is the live dashboard while the worker sends, failures and 429s included, with
no message delivered twice. With no API key a demo LLM of keyword rules answers;
`LLM_PROVIDER=anthropic` and `ANTHROPIC_API_KEY` in `.env` switch to Claude.

http://localhost:8080/durum shows whether the UI reaches the api through nginx, whether
the api reaches the database, whether the migrations are current, how many users the
seed loaded, whether the send service (the worker) runs, and which LLM provider is
active. The same check from a terminal:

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

The UI is on `127.0.0.1:8080`. Health and metrics, as CASE asks: the api (`8081`), the
worker (`8082`) and the mock provider (`8090`) each serve `/healthz` (the process is
up), `/readyz` (503 when a check fails: the database and the migrations, for the api
and the worker) and `/metrics` (Prometheus; [the series](docs/WALKTHROUGH.md#ports-and-metrics)).
The database password is a labelled default for local development only, which the app
refuses in production (D-12, [security](docs/SECURITY.md)).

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
| `make verify` | What CI checks, except the security scans (`make security`, and `scripts/scrub-sessions --check`) and the README run (`scripts/readme-commands`): `lint`, `typecheck`, `test`, `trace` and `smoke`. Run it before calling a change done. |
| `make lint` | gofmt, go vet, golangci-lint (gosec, forbidigo), ESLint, Prettier, shellcheck |
| `make typecheck` | vue-tsc over the app, its tests and the Playwright and Vite configs |
| `make trace` | `scripts/trace-check`: every SPEC requirement is proven or listed in "Not done" |
| `make smoke` | A fresh `docker compose up`, `make status`, the developer tools started and `make devtools-check`, `make e2e` (the browser tests and the API happy path), then down |
| `make devtools-check` | Against the running developer tools (below): Swagger UI and its document, the api through its proxy, Postgres through `db-proxy` |
| `make screenshots` | Against the running stack, on linux/amd64: rewrites the README images in `web/e2e/screenshots/` (A-33) |
| `make security` | gitleaks (tree and history), govulncheck, `npm audit --audit-level=high`, and `make trivy` |
| `make trivy` | Trivy over every image compose runs (backend, web, db, devtools); HIGH and CRITICAL fail |
| `make test-go`, `make test-web`, `make test-shell` | One part of `make test`. `PKG` (a Go package), `FILE` (a vitest or shell test file) and `TEST` (part of the test names) run less: `make test-go PKG=./internal/segment TEST=TestCompileRule`. `make e2e TEST=…` does the same for the browser tests ([one test](docs/DEVELOPING.md#run-one-test)) |
| `make test-down` | Removes the test containers |
| `make eval` | The eval on the real Claude API (below); without `YES=1` it only prints the plan and the estimate |
| `make eval-report RUN=<file>` | Grades a recorded eval run again from its record, with no API call |

Session exports in `ai-sessions/` are scrubbed with `scripts/scrub-sessions --fix`,
and CI fails on anything `scripts/scrub-sessions --check` still finds.

### Developer tools
Two tools for development, off unless you start them, each on `127.0.0.1` only (D-28):

- **API docs:** Swagger UI at http://localhost:8088 on
  [`backend/api/openapi.yaml`](backend/api/openapi.yaml), the OpenAPI 3.1 document of
  every api route (D-27). Tests keep it true to the code: the routes match both ways,
  and every answer the api's tests get is checked against it (NFR-OPS-06). "Try it out"
  calls the running api on the same origin, so it changes the local data as the app
  does.
- **Database:** Postgres for a client such as DBeaver or psql at `localhost:5433`,
  database `scc`, user `scc`, password `scc-local-dev-only` (the local default, D-12).
  Port 5433 leaves 5432 to a Postgres of your own; `DB_PROXY_PORT` and `API_DOCS_PORT`
  in `.env` move the two. The `db` service itself still publishes nothing.

Start them with the app (or add them to a running stack), and check them:

```sh
docker compose --profile devtools up --detach --wait
```

```sh
make devtools-check
```

Only one of them: `docker compose up -d api-docs`, or `docker compose up -d db-proxy`.
A plain `docker compose down` leaves a profile's services running; stop everything with:

```sh
docker compose --profile devtools down
```

### Eval
`make eval` runs the app's two LLM calls over 26 fixed briefs on each model and effort
asked for, and grades every answer with deterministic checks, no LLM judge (EVAL-01,
EVAL-02). Its results chose the app's defaults (EVAL-03, D-09): Sonnet 5.5 at `medium`
for the audience call, Opus 5.5 at `low` with the one-part prompt for the content
call. It calls the real API, so it is not in CI or `make verify`; without `YES=1` it
prints the plan and the cost estimate and stops. The key goes into `.env`. The 26 runs
cost $8.90 ([the long form](docs/EVAL.md): what it measures, cost, variables,
results).

**Opus 5.6 and Sonnet 5.6 were measured on 2026-12-24, and the 5.5 defaults stay** (D-09).
In the final, 78 calls per setting under thresholds set before the first run, Sonnet 5.6
did not earn the change. On the audience call its p95 was 39% longer, with no gain large
enough to count; on the content call 6 of its 78 SMS need two parts with the longest name,
against none. It was also better in places: every audience rule exact (78 of 78 against
76), and copy about 30% faster at the median at half the cost. The Turkish of the two was
not compared, since the blind reading was planned only for a candidate that passed on the
numbers.

The sample:

<!-- ci-skip: needs a real API key -->
```sh
make eval MODELS=claude-haiku-5-5 SMS_PROMPT="current one-part" EVAL_MAX_USD=0.5 LABEL=sample-haiku YES=1
make eval MODELS="claude-sonnet-5-5 claude-opus-5-5" CASES=sample SMS_PROMPT="current one-part" EVAL_MAX_USD=1.5 LABEL=sample-sonnet-opus YES=1
```

Phase 1 (models) and phase 2 (efforts), the runs of 2026-11-30:

<!-- ci-skip: needs a real API key -->
```sh
make eval SMS_PROMPT="current one-part" EVAL_MAX_USD=4 LABEL=phase1 YES=1
make eval MODELS=claude-sonnet-5-5 EFFORTS="low medium" CALLS=audience SMS_PROMPT=one-part EVAL_MAX_USD=1 LABEL=phase2-audience YES=1
make eval MODELS=claude-opus-5-5 EFFORTS="low high" CALLS=content SMS_PROMPT=one-part EVAL_MAX_USD=3 LABEL=phase2-content YES=1
```

The 5.6 models, the runs of 2026-12-24. The last four are one repeat of the final; it ran
three times, and the second time each candidate went first:

<!-- ci-skip: needs a real API key -->
```sh
make eval MODELS="claude-haiku-5-5 claude-sonnet-5-5 claude-sonnet-5-6 claude-opus-5-5 claude-opus-5-6" CASES=sample SMS_PROMPT=one-part EVAL_MAX_USD=0.6 LABEL=models-5-6-sample YES=1
make eval MODELS="claude-haiku-5-5 claude-sonnet-5-6 claude-opus-5-6" SMS_PROMPT=one-part EVAL_MAX_USD=1.6 LABEL=models-5-6-default YES=1
make eval MODELS="claude-sonnet-5-6 claude-opus-5-6" EFFORTS=low SMS_PROMPT=one-part EVAL_MAX_USD=1.5 LABEL=models-5-6-low YES=1
make eval MODELS=claude-sonnet-5-5 EFFORTS=medium CALLS=audience SMS_PROMPT=one-part EVAL_MAX_USD=0.2 LABEL=final-audience-current-1 YES=1
make eval MODELS=claude-sonnet-5-6 EFFORTS=low CALLS=audience SMS_PROMPT=one-part EVAL_MAX_USD=0.2 LABEL=final-audience-candidate-1 YES=1
make eval MODELS=claude-opus-5-5 EFFORTS=low CALLS=content SMS_PROMPT=one-part EVAL_MAX_USD=1 LABEL=final-content-current-1 YES=1
make eval MODELS=claude-sonnet-5-6 EFFORTS=medium CALLS=content SMS_PROMPT=one-part EVAL_MAX_USD=0.35 LABEL=final-content-candidate-1 YES=1
```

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
| A scheduled send waits while the worker runs, or the worker restarts while it waits | Not one request reaches the provider before the time; at the time the send runs as any other | `TestSchedule_NoMessageGoesOutBeforeTheSendTime`, `TestSchedule_WorkerRestartedWhileWaitingSendsOnTime`, `TestSchedule_SendStartsAtTheSendTimeAndCompletes` | B-1 |
| The marketer cancels at the moment the worker takes the first message | Either every delivery is cancelled and none sent, or the cancel is refused and everything is sent | `TestSchedule_CancelRacingTheFirstClaimCancelsAllOrSendsAll`, `TestSchedule_CancelledSendDeliversNothing` | B-1 |
| A link in a message is rewritten to point elsewhere; a mail scanner opens the unsubscribe link | The short link goes only to the stored target; opening the page unsubscribes no one | `TestShortLink_IgnoresTargetInQueryOrHeaders`, `TestUnsubscribe_GetShowsConfirmationWithoutRevoking` | NFR-SEC-05, FR-CNT-15 |
| Logs and errors along a whole campaign | No name, email or phone in any log; the API key never in a log or a response | `TestLogs_FullCampaignFlowLeaksNoPII`, `TestConfig_APIKeyNeverAppearsInLogsOrResponses` | NFR-SEC-03, NFR-SEC-04 |

## Measurements
With the mock's random failures off, 1,000 messages per channel, both channels at once,
on one worker ([details](docs/MEASUREMENTS.md)):

| When | Messages a second, per channel | Rate-limit 429s from the mock |
|---|---|---|
| Slice 5, 2026-12-01 (pull request #9) | 97.8 to 98.5 | 0 |
| Slice 8, 2026-12-01, after the send lock, three runs | 97.5 to 97.8 | 0 |
| After B-1, 2026-12-02, whose claim also reads the approval's send time, three runs | 97.4 to 98.1 | 0 |

The limit, not the database, sets the speed. A send of 2,502 with the worker killed
mid-send delivered every accepted message exactly once; the sample campaign of 532
messages ended 7.7 to 10.2 s after approval on a clean clone.

## Security
Secrets come only from the environment, with no default except the local database
password, which production refuses (D-12); logs show them as
`[redacted]`. CI runs gitleaks, the session scrub check, govulncheck, `npm audit` and
Trivy, with image-scan exceptions only in `.trivyignore.yaml`, each with a reason and an
expiry. Dependabot proposes monthly updates; its security updates do not wait for the
month, but it has none for Docker images, so between two runs only Trivy in CI finds a
vulnerable one, among the images we run. The short link goes only to its stored target,
the unsubscribe link asks before it acts (RFC 8058), and the backend runs distroless,
non-root and read-only. [The long form](docs/SECURITY.md); the threat model is
`.claude/claude-security-guidance.md`.

## Known limitations
What the app leaves out on purpose, each with what a real system would do, is in
[the table](docs/LIMITATIONS.md), which SPEC §2.2 holds too. In short: no login, roles,
SSO or four-eyes approval; mock providers only, with no delivery reports, İYS, DKIM or
registered sender ID; one sending worker at a time, so scaling out needs a distributed
limiter first, and a broker such as RabbitMQ or Kafka only later (the thresholds are
assumptions); our own short link; no pause, resend or frequency cap; a scheduled send
that can be cancelled but not moved, and that never expires by itself when late; one
tenant, a Turkish UI; metrics ready for Prometheus but no Prometheus server, Grafana,
alerts or tracing; and Turkish grammar caught at approval, not by a check. The same page
holds the notes on scale, İYS, the link shortener and idempotency at real providers,
with their sources, and the code tour's findings that stay.

## Runbook
The commands run from the repository's root. The ports are those of [Run](#run)
([ports and metrics](docs/WALKTHROUGH.md#ports-and-metrics)).

| Situation | Look | Do |
|---|---|---|
| A service is not healthy after `docker compose up` | `docker compose ps`, then `docker compose logs <service>` | Fix what the log says and run `docker compose up` again; every service waits for the ones it needs |
| The status page (http://localhost:8080/durum) shows a red row | `make status` prints the same check as JSON | The row names the part: the database, the migrations, the seed or the worker; `docker compose logs <service>` says why |
| The dashboard says "Durdu" (the worker's heartbeat is older than 15 s) | `docker compose ps worker`, `docker compose logs --tail 50 worker` | `docker compose restart worker`. Leases run out after 30 s and the deliveries are claimed again; the idempotency keys keep anything from going out twice |
| The dashboard says "Gecikti": a scheduled send's time passed and nothing went | `docker compose ps worker`, `docker compose logs --tail 50 worker` | Nothing expires by itself (D-29). If late is too late, "Gönderimi iptal et" first, so the send does not go out when the worker is back. Then `docker compose restart worker`: a send that was not cancelled starts at once |
| The dashboard says "Bekliyor", with retries | `docker compose logs --tail 50 mock-provider`, and the worker's `scc_provider_requests_total` at http://127.0.0.1:8082/metrics | The provider is failing or slow; the worker keeps retrying for up to 5 attempts per message |
| The dashboard says "Sırada" | The count of messages ahead | Nothing: other campaigns' messages go first |
| A second worker was started (`docker compose run worker`, or on another host) | Its own log says "another worker holds the send lock; standing by": `docker compose ps -a` names it (`scc-worker-run-…`), and `docker logs <name>` shows the log; `docker compose logs worker` shows only the first | Nothing: it takes over when the first stops |
| "Teknik bir sorun oluştu." (`llm_rejected`) | `docker compose logs --tail 50 api` | The key, the model or a setting in `.env` is wrong; fix it and run `docker compose up -d api`, which starts the api again with it |
| "Yapay zekâ hizmetine ulaşılamadı" (`llm_unavailable`) | `make status` shows which LLM is active, and `docker compose logs --tail 50 api` the failed calls | Try again later: the Claude API was unreachable, overloaded or rate-limited after the SDK's own retries |
| `make trivy` (or `make security`) fails on a HIGH in the web, db or devtools image whose fixed version it names | The image's `apk upgrade` layer came from Docker's build cache, made before the fixed package was out; CI builds without that cache. Seen in this repo on 2026-12-01 (Trivy named OpenSSL 3.5.9-r2 as the fix) and on 2026-12-02 (3.5.10-r0); a build without the cache installed it | `docker compose build --no-cache web db` and `docker compose --profile devtools build --no-cache api-docs`, then run the scan again |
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

Not in `.claude/`, so not in the table: Claude Code's advisor, a second model
(Fable 5.2) that the working agent consulted before it committed to an approach and
before it called work done: 41 answers in 19 of the 20 sessions up to B-1. It is set
in the user's own settings, so a clone does not get it
([the sessions' note](ai-sessions/README.md#the-advisor)).

The hooks run on the contributor's machine, so they need host tools that the app itself
does not (NFR-OPS-03): bash, jq, Go (for gofmt) and `npm ci` in `web/` (for prettier).

## Looking back
At delivery the user had Claude give a tour of the code and answered its questions
(`ai-sessions/09b-code-tour.txt`). It found no correctness bug; three of its findings
are fixed in slice 8 and four are known limitations. [The long form](docs/LOOKING-BACK.md)
holds what held up, what is more than it needs to be, the three components that would be
split next (`SendDashboard.vue`, `ContentEditor.vue`, `ApprovalPanel.vue`), and the full
list of where the agent was wrong, each with the session line that shows it. The most
striking:
- **A changed discount got through.** The number check let `%  35` pass against a
  brief's %30, the content error D-04 calls the most dangerous; the slice-reviewer
  found it (`05b-content.txt:3544`).
- **A delivered message could end "failed".** The attempt cap ended `failed` a message
  the provider had accepted (`08-send.txt:8385`), and Go's `net/http` resent dropped
  POSTs by itself, past the retry, backoff and limiter (`08-send.txt:8435`); the
  slice-reviewer found both.
- **A security test tested a stand-in.** The API key leak test ran against a stand-in,
  not the real handler (`03-skeleton.txt:8425`).
- **A proof taken on the wrong library.** It showed gosec catching SQL built from strings
  on `database/sql`, while the project uses pgx, where gosec sees nothing
  (`03-skeleton.txt:5824`); since then an independent reviewer ends every slice (D-14).
- **A guard that leaked round after round.** Its `.env` hook parsed Bash with regular
  expressions, and the reviewer kept finding bypasses (`03b-skeleton.txt:5178`) until
  the user stopped the approach (`03b-skeleton.txt:5867`); the hook now blocks in doubt
  (D-16).
- **The user's layout dropped without a word.** The two columns the user chose were
  built as one (`05-content.txt:8`); the layout is now written down (D-11).

## Sources
Every claim about the outside world in this README and in the documents under `docs/`
carries its link and the date it was checked where it is made;
[the list](docs/SOURCES.md) gathers them. SPEC §13 holds the research behind the spec.

## Not done
Every requirement that is still open, with the reason. `scripts/trace-check` fails
when an open requirement is missing from this list. The core (SPEC §6-§9) is done.

Of the CASE's four optional bonuses, the CI pipeline is done: it was made part of the
core (DEL-07), and GitHub Actions runs six jobs on every pull request, `lint`, `test`,
`security`, `image-scan`, `trace` and `readme-smoke`. Scheduled send (B-1) is done too
([How the case is met](#how-the-case-is-met), D-29). The other two were not started:
PLAN §1 starts a bonus only after the core gate, and after it the user chose B-1:

- B-2 (CASE bonus, not started): content in the user's language
- B-3 (CASE bonus, not started): A/B variants

Not from the CASE, but the user's own idea, from reading the generated copy:

- B-4 (not started): an LLM judge of the copy's Turkish grammar and fluency for the
  eval (the user's request, 2026-12-01)
