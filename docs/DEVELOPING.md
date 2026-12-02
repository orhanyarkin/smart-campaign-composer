# Developer guide

For a developer, or an agent, new to the code: where things live, how a campaign
moves through them, and the three changes most likely to come first. The rules
(invariants, conventions, branches and pull requests) and the full command list are in
[`CLAUDE.md`](../CLAUDE.md), and this page does not repeat them. The requirements are in
[`SPEC.md`](SPEC.md) and the reasons in [`DECISIONS.md`](../DECISIONS.md).

## Editor setup
Building and testing need nothing on the host but Docker, make and git, since all of
it runs in containers. An editor is different: without the toolchains on the host it
marks correct code as errors.
- **Web:** run `npm ci` in `web/` once, and again when `web/package-lock.json`
  changes, with Node 26 (`engines` in `web/package.json`, the version `web/Dockerfile`
  builds with). The editor's Vue and TypeScript support then finds the types of `vue`,
  `vitest`, `@vue/test-utils` and the rest. Without it every such import shows as an
  error. The Claude Code format hook needs the same install for Prettier (README "AI
  tooling"). The containers never use this `node_modules`: `web/.dockerignore` keeps
  it out of the images, so a folder installed on macOS or Windows does not reach the
  Linux build.
- **Go:** Go 1.27 or newer (`backend/go.mod`) for gopls, which downloads the modules
  itself.
- **Line endings:** `.gitattributes` and `.editorconfig` keep every file LF on every
  platform (NFR-OPS-08). An editor that ignores `.editorconfig` and saves a script with
  CRLF on Windows breaks it in the container.

## The map
### Backend (`backend/`, one Go module)
Six binaries in `cmd/`, built into one image: `api`, `worker`, `mockprovider`, and the
one-shot jobs `migrate` and `seed`. `eval` is `make eval`'s runner and is not in
compose's default services.

`internal/`, along the path of a request:

| Package | What it holds |
|---|---|
| `httpapi` | What every process shares over HTTP: the error envelope (`WriteError`), request ids, access logs, panic recovery, the server with its timeouts, the event stream |
| `campaign` | The campaign and its HTTP API: routes in `http.go`, the brief and its states (`campaign.go`), the audience step (`audience.go`), content (`content.go`, streamed in `content_http.go`), the marketer's edit (`edit.go`), the approval that writes the queue (`approve.go`), the scheduled send's cancel (`schedule.go`), the dashboard (`stats.go`, `events.go`), the short link and unsubscribe |
| `segment` | The audience rule: decode, whitelist validation, the plain-Turkish description, the compile to SQL with every value bound, the JSON schema the LLM answers in, the field catalog the screen shows |
| `content` | The copy and every check it passes: shape, placeholders, links, numbers against the brief, the legal footer, the limits after a worst-case render, SMS parts |
| `llm` | One structured call behind an interface, the repair loop (`generate.go`), the streamed call and its incremental JSON parser; `anthropic` (the SDK adapter), `mock` (the demo LLM), `prompts`, `llmtest` (the scripted client of the tests) |
| `jsonschema` | Builds the schemas of the structured outputs, with their properties in order |
| `store`, `store/migrate` | The pgx pool, and the migration runner with the SQL files in `sql/` |

The send path, in the worker:

| Package | What it holds |
|---|---|
| `queue` | The `deliveries` table as a queue: batch claim with `SKIP LOCKED`, the lease token |
| `sender` | The worker's loop: the send lock, the per-channel rate limiter, render and consent at send, retries, the 429 pause, the heartbeat |
| `provider` | The request one message becomes, and the HTTP adapter with its idempotency key |
| `mockprovider` | The mock provider, with its failures, latency, rate limit and dedupe |

Around them: `config` (the environment, read once, and `Secret`), `clock` (the only
reader of wall time), `obs` (logger, metrics, health endpoints), `seed` (the demo data)
and `eval` (`make eval`). Tests only: `store/pgtest` (a database per test),
`sendtest` (approved campaigns for the send tests) and `openapitest` (answers checked
against the API document).

### Web (`web/`, Vite, Vue 3, TypeScript)
- `src/views/CampaignView.vue` is the campaign page: the steps on top, the reference
  column (brief, audience summary) and the current step's panel.
- `src/components/`: one panel per step (`AudiencePanel`, `ContentEditor` with
  `ContentMessages` and `MessageEdit`, `ApprovalPanel` with `ApprovalSummary`,
  `SendDashboard`), and `ui/`, the shared components. Views use them and do not restyle
  them.
- `src/api/`: the api client (`campaigns.ts`) and the sentences for the content
  problem codes (`problems.ts`). `src/composables/`: the content stream, the send
  stream, the live limits, the schedule window, the theme.
- `src/styles/tokens.css` holds every design value. `.claude/skills/ui-taste/` holds the
  visual and writing rules every screen change follows.
- `e2e/`: the Playwright tests and the README screenshots.

### A campaign through the files
1. **Brief.** `CampaignView` creates the campaign (`POST /api/campaigns`).
2. **Audience.** `POST …/audience` (`campaign/audience.go`) asks the LLM for a rule
   (`llm/generate.go`, the prompt in `llm/prompts/audience.go`), then `segment`
   decodes and validates it and counts each channel with consent added by code.
   `AudiencePanel` shows the sentence and the counts.
3. **Messages.** `POST …/content/generate` streams the copy field by field
   (`campaign/content_http.go`, `llm/stream.go`), and `content` checks it before it is
   saved. `ContentEditor` shows it, and `MessageEdit` saves the marketer's edit
   (`PUT …/content`).
4. **Approval.** `POST …/approve` (`campaign/approve.go`) counts again, freezes the
   audience and writes one `deliveries` row per person and channel, in one
   transaction.
5. **Send.** The worker (`sender`) claims deliveries from `queue`, checks consent
   again, renders, and sends each through `provider` to `mockprovider`.
   `SendDashboard` follows the event stream `GET …/events` (`campaign/events.go`),
   whose states `campaign/stats.go` counts.

## Add a segment field or operator
The whitelist is the security boundary of the audience (D-02): the LLM may name only
what it lists, and only fixed SQL fragments reach the database. A new field or
operator is a change to D-02's whitelist and to FR-AUD-02 in SPEC, made in the same
change as the code.

1. `segment/rule.go`: the `Field` (or `Op`) constant, in `Fields` (or `Ops`). An event
   field also goes in `IsEvent`.
2. `segment/validate.go`: its entry in `whitelist`, with the parameters each operator
   takes (`params`). An event field uses `eventOps`.
3. `segment/compile.go`: its SQL fragment in `fragments`, a constant with `?` for
   every value. Never put a value into the text. An event field uses
   `eventFragments`.
4. `segment/describe.go`: how the rule reads in plain Turkish (`events` for an event
   field, a `case` in the switch otherwise).
5. `segment/catalog.go`: the label and description the screen shows when a brief asks
   for something the rule cannot express. No web change is needed: the screen reads
   the catalog from the api.
6. The data: a new user column or event kind is a new migration in
   `store/migrate/sql/` (an event kind changes the `CHECK` on `user_events.kind` in
   `0002`, so it needs a new file that alters it), and `seed/generate.go` fills it.
7. The LLM: the field list in the system prompt (`llm/prompts/audience.go`) is written
   by hand. The JSON schema (`segment/schema.go`) comes from the whitelist by itself.
   Add the demo LLM's keywords (`llm/mock/demo.go`), so the app without a key finds
   the field too.
8. `backend/api/openapi.yaml`: the `field` and `op` enums of the rule.
9. Tests: the cases of `TestDescribeRule_CoversEveryWhitelistedFieldOperatorPair` and
   `TestSegmentRule_AcceptsEveryWhitelistedFieldOperatorPair`. The first fails until
   the new pair has a description case. `TestCompileRule_UsesOnlyWhitelistedIdentifiers`,
   the schema tests and the SQL guard (`store/sqlguard_test.go`) then check it as they
   check every pair. Add a query test with the seed's data in `segment/query_test.go`.
10. The eval: briefs that use the field in `internal/eval/cases.json`. The
    prompt changed, so the eval's numbers in `eval/results/` are for the old prompt.
    `make eval` calls the real API and costs money, so the user runs it.

## Add an endpoint
1. Register the route in `campaign/http.go` (`Register`, Go 1.22 patterns such as
   `"POST /api/campaigns/{id}/approve"`), and write the handler. Errors go through
   `httpapi.WriteError` with a `code` and a Turkish `message`, which FR-UI-03's check
   reads for semicolons. When the screen must say more than the message, it words the
   code itself (D-21).
2. Describe it in `backend/api/openapi.yaml`: the path and method, the request, every
   status it answers with its schema, the error `code`s each status can carry, the
   headers, and for an event stream its events (`x-events`).
3. The tests keep the two together (NFR-OPS-06, D-27):
   - `TestOpenAPI_DocumentListsExactlyTheRoutesTheAPIServes` (`cmd/api`) fails on a
     route without the document, and on a document path without a route;
   - `TestOpenAPI_EveryOperationAnswersAsDocumented` calls every documented operation
     through the real wiring, so add a call for the new one to its walk;
   - every answer the campaign tests get goes through `openapitest`, which fails on a
     field, status, code or header the document does not list.
4. A route outside `/api/` and `/r/` also needs a `location` in `web/nginx.conf` and
   in `tools/devtools/api-docs.conf`.
5. The web client goes in `web/src/api/campaigns.ts`. Swagger UI (`docker compose
   --profile devtools up -d`, http://localhost:8088) shows the document and calls the
   running api.

## Run one test
Every test runs in containers. `PKG`, `FILE` and `TEST` narrow the test targets; empty,
they run everything:

| What | Command |
|---|---|
| A Go package, or one test in it | `make test-go PKG=./internal/segment TEST=TestCompileRule` |
| Several Go packages | `make test-go PKG="./internal/campaign ./internal/segment"` |
| A vitest file, or a test in it | `make test-web FILE=src/components/SendDashboard.test.ts TEST='Dashboard shows'` |
| A shell test file, or a test in it | `make test-shell FILE=scripts/test/hooks_test.sh TEST=env` |
| A browser test, against the running stack | `make e2e TEST='status page'` |

- `PKG` is a package path from `backend/`, `FILE` a path from `web/` (vitest) or from
  the repository root (shell).
- `TEST` is a regular expression for Go (`-run`) and Playwright (`-g`), a pattern for
  vitest (`-t`), and a plain substring for the shell runner (`-k`). Avoid quotes in it.
- `make test-go` starts the test Postgres first, and each test gets a database of its
  own. `make test-down` removes it.
- `make test-web` rebuilds the `web-dev` image first, since the image holds a copy of
  `src/`. A bare `docker compose run web-dev` would test the copy from the last build.
- A new test carries `Covers:` with its requirement and a name that states it.
  [`CLAUDE.md`](../CLAUDE.md) has the conventions, and `make trace` checks them.

Before calling a change done, `make verify` runs everything CI runs.
