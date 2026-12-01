# Smart Campaign Composer

A marketer writes a campaign brief in plain language. Claude turns it into an audience
rule and SMS/email copy, a human approves it, and the messages go through a queue to a
mock provider while a dashboard shows live status. Vue frontend, Go backend; everything
runs in Docker.

> **Status:** slices 1-7 are built (slice 6 was merged into slice 5). A brief becomes a
> validated audience rule, counted per channel on 5,000 seeded users, and then an SMS
> and an email that stream onto the screen field by field and pass the backend's checks
> before approval opens. The eval compared the three Claude models on 26 briefs and
> chose the models in D-09. Once approved, the messages go through the queue to the mock
> provider, with its failures, and the send step is a live dashboard. Slice 8 finishes
> this README. "Not done" below lists every requirement that is still open.

- Requirements: [`docs/SPEC.md`](docs/SPEC.md) (the case brief is
  [`docs/CASE.md`](docs/CASE.md))
- Decisions: [`DECISIONS.md`](DECISIONS.md)
- Delivery order: [`docs/PLAN.md`](docs/PLAN.md)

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
both steps say it is a setting to fix and to tell the technical team, since trying
again gets the same answer (`llm_rejected`). An audience whose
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
| Plugin `gopls-lsp` | Go language server: definitions, references and diagnostics in `backend/`. | Used: its diagnostics flagged a deprecated `ast.Ident.Obj` in a subagent's SQL guard draft (`ai-sessions/04-audience.txt`) (TOOL-04) |
| Plugins `typescript-lsp` and `jdtls-lsp`, turned off | Both are on in the user's own Claude Code settings; `.claude/settings.json` turns them off for this repository (the user's decision, 2026-12-01). The TypeScript code lives under `web/`, and a TypeScript language server started at the repository root does not find it, so it reports errors that are not there; `make typecheck` (vue-tsc) checks that code. There is no Java in the project. | Proof `.claude/settings.json` (TOOL-04) |
| Plugin `go` (go-skills) | Go guidance for writing and reviewing the backend. | Used: loaded while writing the first Go package (config, clock, lint rules) in `ai-sessions/03-skeleton.txt` (TOOL-04) |
| Plugin `vue-best-practices` | Vue 3 Composition API and TypeScript guidance for `web/`. | Used: loaded in `04-audience`, `05b-content` and `07-approval` (TOOL-04) |
| `.claude/skills/ui-taste/SKILL.md` | The project's visual rules for every change under `web/src`: the "Tezgah" direction (steps, no cards, one accent, the rule sentence ahead of the counts), the design tokens, the shared components, Vue motion, the accessibility rules of NFR-A11Y-01, a don't list and a screenshot checklist. Adapted from the user's personal ui-taste skill, without its third-party screenshots. | `test_ui_taste_skill_tokens_match_web_tokens`: its tokens equal `web/src/styles/tokens.css` (TOOL-08) |
| Plugin `context7` | Current library documentation while writing code against a pinned version. | Used once: how Vite's `?raw` CSS import behaves under vitest (`ai-sessions/04-audience.txt`) (TOOL-04) |
| Plugin `security-guidance` | Pattern warnings on edits, and a review of the diff at the end of a turn and on each commit and push, with `.claude/claude-security-guidance.md` added to its review prompt. | It runs on every edit, commit and push and speaks only when it finds something; no session export shows a finding from it (TOOL-04) |

Removed before delivery (TOOL-04): the plugin `frontend-design`, planned for the UI
foundation in slice 1, which no session ever loaded.

The hooks run on the contributor's machine, so they need host tools that the app itself
does not (NFR-OPS-03): bash, jq, Go (for gofmt) and `npm ci` in `web/` (for prettier).

## Not done
Every requirement that is still open, with the slice planned to close it
(`docs/PLAN.md`). `scripts/trace-check` fails when an open requirement is missing from
this list, and each slice removes its own IDs when it closes them.

- DEL-03 (planned: S8)
- NFR-OPS-05 (planned: S8)
- TOOL-04 (planned: S8)
- B-1 (planned: bonus, only after the core gate)
- B-2 (planned: bonus, only after the core gate)
- B-3 (planned: bonus, only after the core gate)
- B-4 (planned: bonus, only after the core gate): an LLM judge of the copy's Turkish
  grammar and fluency for the eval (the user's request, 2026-12-01)
