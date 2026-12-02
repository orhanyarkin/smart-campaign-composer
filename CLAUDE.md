# Smart Campaign Composer

A marketer writes a campaign brief in plain language. Claude turns it into an audience
rule and SMS/email copy, a human approves it, and the messages go through a queue to a
mock provider while a dashboard shows live status. Vue frontend, Go backend; everything
runs in Docker.

## Source documents
- `docs/CASE.md`: the case brief and the source of truth for requirements. Read-only.
- `.claude/claude-security-guidance.md`: threat model and security rules.
- `docs/SPEC.md`: scope, requirements with acceptance criteria and proving tests,
  assumptions and suggestions. Keep code, tests and spec in sync.
- `DECISIONS.md`: architectural decisions with the options, reasons and costs. A decision
  changes only by editing its entry, in the same change as the code and the spec.
- `docs/PLAN.md`: the delivery order in vertical slices: what each slice closes, the
  definition of done, the session it runs in, and the cut order.

## Working agreement
- If a request has a problem, or research gives a different result than the request
  assumes, say so before acting on it.

## Branches and pull requests (D-18, TOOL-10)
- Every piece of work starts from an up-to-date `main` on its own branch, made with
  `git switch -c <name>`: `s<N>-<name>` for a slice (`s1-audience`), a short kebab-case
  name otherwise (`ci-speed`). Never commit on `main`, and never push to it.
- Commit on the branch as the work goes. Push it (`git push -u origin <name>` the first
  time) and open a pull request with `gh pr create --body-file <file>`; it targets
  `main` by default, so it needs no `--base`. The description says what changed and
  why, the SPEC IDs it closes and starts, how it was verified, and any measurements. CI
  runs on the pull request.
- When: a slice opens its pull request early, as a draft (`gh pr create --draft`), so
  CI runs on every push. It pushes after each logical step with `make verify` green,
  not after every small commit (CI minutes), keeps the description current, and marks
  the pull request ready (`gh pr ready`) when the slice is done. Other work opens its
  pull request when it is done and `make verify` is green.
- At the end of a slice, run the `slice-reviewer` before marking the pull request ready
  (or, without a draft, before opening it). Fix each finding or write down why it
  stays, then post all of them as one comment (`gh pr comment --body-file <file>`): a
  table with severity, `path:line`, the finding, and the outcome (fixed in `<commit>`,
  or kept: reason).
- When the work changes a screen, run the `ux-reviewer` first (D-20, TOOL-11): take
  the screenshots the ui-taste skill describes, write a manifest of the states, and
  give it both. Handle and post its findings the same way (screen and file instead of
  `path:line`).
- Never rewrite pushed history; review fixes are new commits.
- Only the user merges. After the merge, switch to `main` and pull before the next
  branch. A slice's session exports are committed on its branch, so they are part of
  its pull request.
- `permissions.deny` blocks `gh pr merge` and the literal pushes
  `git push origin main…` and `git push origin HEAD:main…`. The push hook
  (`.claude/hooks/block-push-main.sh`) blocks, in doubt, any command with `git push`
  while `main` or a detached HEAD is checked out, or when the same command also names
  main, switches branch, or pushes every branch. So run `git push` as a Bash command of
  its own. They bind Claude only.

## Invariants (do not change without an explicit decision)
- LLM output is untrusted. It must be structured JSON and is validated in the backend
  before anything uses it.
- SQL is never built from LLM output. Segment rules map to whitelisted fields and
  operators and run as parameterized queries.
- Character limits (SMS 160, email subject 80) are counted in runes, after
  personalization variables such as `{{first_name}}` are rendered.
- Channel consent is checked twice: in the audience query and again at send time.
- Every send carries an idempotency key, so a retry never delivers the same message to
  the same person twice.
- Nothing is sent without explicit human approval.
- Tests use the mock LLM only and never need a real `ANTHROPIC_API_KEY`.
- Never read, write or print `.env`. Config changes go to `.env.example`.
- Test names state the requirement they prove, e.g.
  `TestSMS_RejectsBodyOver160RunesAfterRender`.

## Commands
Everything runs in containers; `make help` lists the targets.
- **Run `make verify` before saying a task is done.** It runs `lint`, `typecheck`,
  `test`, `trace` and `smoke`: what CI checks, except the security scans (`make security`)
  and the README run (`scripts/readme-commands`).
- `docker compose up` starts the app (UI at http://localhost:8080); `make status` and
  `make e2e` check a running stack; `docker compose down` stops it.
- `docker compose --profile devtools up -d` adds the developer tools (D-28): Swagger UI
  at http://localhost:8088 and Postgres for a client at localhost:5433, on 127.0.0.1
  only; `make devtools-check` checks them; `docker compose --profile devtools down`
  stops everything (a plain `down` leaves them running).
- An api route or answer changes together with `backend/api/openapi.yaml` (D-27): the
  Go tests check every answer against it and fail on any difference.
- `make test` (Go with `-race` against the test Postgres, vitest, shell tests),
  `make test-go`, `make test-web`, `make test-shell`; `make test-down` removes the test
  containers.
- `make lint`, `make typecheck`, `make trace`, `make security` (gitleaks, govulncheck,
  npm audit, and `make trivy` for the images).
- One package, file or test: `make test-go PKG=./internal/<pkg> TEST=<name>`,
  `make test-web FILE=src/<path>.test.ts TEST=<name>`,
  `make test-shell FILE=scripts/test/<name>_test.sh TEST=<name>`, `make e2e TEST=<name>`
  ([`docs/DEVELOPING.md`](docs/DEVELOPING.md#run-one-test)).
- `make eval` calls the real Claude API and spends the user's money. Claude prepares
  the command and its estimate, and the user runs it; without `YES=1` it only prints
  the plan and the estimate. `make eval-report RUN=<file>` grades a recorded run again
  with no call.
- `make demo` records the README demo GIF from the running stack, with its LLM (D-30).
  On the real API a take costs a few cents, so it runs only when the user asks for a new
  GIF. `make demo-gif` makes the GIF again from the last recording, with no call. Show
  the user a new GIF before committing it. Neither runs in CI.
- Go module changes run on the host (`cd backend && go get … && go mod tidy`), since
  the toolbox mounts the repo read-only.
- After a session export: `scripts/scrub-sessions --fix`, then `--check`.

## Conventions
- Every test carries `Covers: <ID>` on the comment lines directly above its declaration
  (`// Covers:` in Go and TS, `# Covers:` in shell). A vitest or Playwright test puts its
  full SPEC name in the `it()`/`test()` call, with no `describe` prefix.
- When a commit closes an ID, remove it from README "Not done" and update the SPEC
  "Code" paths in the same commit. trace-check fails on an open ID missing from the list.
- New files and larger changes are written with the Write or Edit tool. Small,
  mechanical edits may use `sed` or a similar tool; the format hook runs only after
  Write and Edit, so `make verify` (lint) catches a code file left unformatted. Never
  write a file with a Bash heredoc (`cat > file <<EOF`, `python3 - <<EOF`, `tee`).
- Commit messages are written to a file with the Write tool and passed with
  `git commit -F <file>`; no `-m` text and no heredoc.
- The `.env` hook blocks, in doubt, any Bash command whose text names `.env`, including
  a commit message, a heredoc or a search pattern (D-16); the heredoc and commit rules
  above avoid those false alarms. It also blocks `docker inspect` and `env`/`printenv`
  in a container; use `docker compose ps` for health.
- If the hook blocks a Bash command, do the job with Read, Grep, Edit or Write when they
  can (their deny rules still apply). Ask the user before any other Bash workaround.

## Layout
- `docs/`: `CASE.md`, `SPEC.md`, `PLAN.md`, `DEVELOPING.md` (the developer guide:
  editor setup, the package map, adding a segment field or an endpoint, running one
  test), and the README's long forms (`WALKTHROUGH.md`, `EVAL.md`, `MEASUREMENTS.md`,
  `SECURITY.md`, `LIMITATIONS.md`, `LOOKING-BACK.md`, `SOURCES.md`). The README keeps
  a short summary of each, its `sh` blocks (CI runs them), the AI tooling table, the
  table beyond the happy path, the runbook and the headings SPEC's Proofs name.
- `backend/`: one Go module.
  - `cmd/{api,worker,mockprovider,migrate,seed,eval}`: one binary each, built into one
    image.
  - `api/openapi.yaml`: the api's OpenAPI 3.1 document (D-27);
    `internal/openapitest` checks the tests' answers against it (tests only).
  - `internal/eval`: the eval's cases (`cases.json`), graders, runner, report and
    ledger; `eval/` at the repo root holds `prices.json` and the committed `results/`.
  - `internal/config` (env, validation, `Secret`), `internal/clock` (the only wall-time
    reader), `internal/obs` (logger, metrics, health), `internal/httpapi` (middleware,
    error envelope, handlers), `internal/store` (pgx pool), `internal/store/migrate`
    (runner and `sql/`), `internal/store/pgtest` (per-test databases).
  - The send path: `internal/queue` (the Postgres queue: batch claim, lease token),
    `internal/sender` (the worker's loop: the send lock that lets one worker send at a
    time, rate limiter, render and consent at send, retry and 429 pause),
    `internal/provider` (the request of one message and its HTTP adapter),
    `internal/mockprovider` (the mock provider and its failure profile),
    `internal/sendtest` (approved campaigns for the send tests).
  - `.golangci.yml`: gosec and the forbidigo rules.
- `web/`: Vite + Vue 3 + TypeScript. `src/views`, `src/api`, `src/styles` (`tokens.css`,
  the only place for design values, and `base.css`), `src/components/ui` (the shared
  components), `src/composables`, `public/theme-init.js`, `e2e/` (Playwright),
  `demo/` (the README demo's recorder, not a test), `nginx.conf`, `eslint.config.js`.
  Every UI change follows `.claude/skills/ui-taste/`.
- `scripts/`: `trace-check`, `readme-commands`, `scrub-sessions` and the allowlist;
  `scripts/test/` holds the shell tests and their runner.
- `tools/Dockerfile`: the toolbox image for tests, lint and scripts;
  `tools/trivy/Dockerfile`: the pinned image scanner; `tools/gitleaks-tree.toml`: the
  working-tree secret scan, which skips the local env files git ignores;
  `tools/devtools/`: the developer tools' image (Swagger UI and the database proxy,
  D-28).
- `db/Dockerfile`: the local-development Postgres (upstream plus `apk upgrade`).
- `.trivyignore.yaml`: image-scan exceptions, each with a path, a reason and an expiry.
- `compose.yaml`: the app services, plus the `test` profile (`tools`, `test-db`,
  `web-dev`, `e2e`, `trivy`), the `eval` profile (`eval`, which may write only
  under `eval/`), the `devtools` profile (`api-docs`, `db-proxy`) and the `demo`
  profile (`demo`, which writes `.demo/` and `docs/media/`).
  `compose.ci.yaml`: CI only, the toolbox's Go cache mounts for the lint and test jobs
  (D-17).
- `.github/workflows/ci.yml`: the jobs `lint`, `test`, `security`, `image-scan`,
  `trace` and `readme-smoke`. `.github/dependabot.yml`: weekly dependency updates.
- `.claude/`: `settings.json`, `hooks/` (`block-env-bash.sh`, `block-push-main.sh`,
  `format.sh`), `agents/slice-reviewer.md` (run it at the end of each slice, before
  marking the pull request ready), `agents/ux-reviewer.md` (run it on the screenshots
  whenever a screen changes), `skills/ui-taste/` (the project's UI rules, writing
  rules and tokens), `claude-security-guidance.md`.
