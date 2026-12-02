# Every target runs in containers, so the host needs only Docker (with compose v2),
# make and git (NFR-OPS-03).
SHELL := bash
.SHELLFLAGS := -eu -o pipefail -c
.DEFAULT_GOAL := help

COMPOSE ?= docker compose
TOOLS := $(COMPOSE) --profile test run --rm tools
GO := $(COMPOSE) --profile test run --rm -w /src/backend tools
WEB := $(COMPOSE) --profile test run --rm web-dev
# Every image compose runs outside the test and demo profiles, the devtools profile's
# included.
SCAN_IMAGES := scc-backend:local scc-web:local scc-db:local scc-devtools:local

.PHONY: help tools-image web-image test test-go test-web test-shell lint lint-go lint-web lint-shell typecheck trace security gitleaks npm-audit govulncheck trivy test-down status e2e devtools-check screenshots demo demo-gif smoke verify eval eval-report

verify: lint typecheck test trace smoke ## Run before saying a task is done: what CI checks but the security scans and the README run

help: ## List the targets
	@grep -E '^[a-z-]+:.*## ' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  %-12s %s\n", $$1, $$2}'

tools-image:
	@$(COMPOSE) --profile test build --quiet tools

web-image:
	@$(COMPOSE) --profile test build --quiet web-dev

test: test-go test-web test-shell ## Run every test, in containers

# One package, file or test instead of all (docs/DEVELOPING.md): PKG is a Go package
# path from backend/ (./internal/segment), FILE a vitest file from web/ or a shell test
# file from the repo root, and TEST a part of the test names (Go -run and Playwright -g
# take a regular expression, vitest -t a pattern, the shell runner a plain substring).
# Empty, they run everything, as CI does. They are set here, not taken from the
# environment, so an exported TEST cannot narrow make test or make verify. TEST is read
# with $(value), so a "$" in a regular expression reaches the test runner as typed.
# FILE goes to both test-web and test-shell, so give it to one of them, not to make test.
PKG := ./...
FILE :=
TEST :=

test-go: tools-image ## Go tests with the race detector, on the mock LLM and no API key (PKG, TEST)
	@$(COMPOSE) --profile test up --build --detach --wait --quiet-pull test-db
	$(GO) go test -race -count=1 $(if $(TEST),-run '$(value TEST)') $(PKG)

test-web: web-image ## vitest with jsdom (FILE, TEST)
	$(WEB) npm test -- $(FILE) $(if $(TEST),-t '$(value TEST)')

test-shell: tools-image ## Shell tests: scripts, hooks, CI and Claude settings (FILE, TEST)
	$(TOOLS) scripts/test/run.sh $(if $(TEST),-k '$(value TEST)') $(FILE)

lint: lint-go lint-web lint-shell ## Run every linter, in containers

lint-go: tools-image ## gofmt, go vet and golangci-lint (gosec, forbidigo)
	$(GO) bash -euo pipefail -c 'unformatted="$$(gofmt -l .)"; \
	  if [[ -n "$$unformatted" ]]; then echo "gofmt needed:"; echo "$$unformatted"; exit 1; fi'
	$(GO) go vet ./...
	$(GO) golangci-lint run ./...

lint-web: web-image ## ESLint (vue/no-v-html is an error) and Prettier
	$(WEB) npm run lint

typecheck: web-image ## vue-tsc over the app, its tests and the Vite config
	$(WEB) npm run typecheck

lint-shell: tools-image ## shellcheck over every shell script in the repo
	$(TOOLS) bash -euo pipefail -c 'files="$$(git ls-files --cached --others --exclude-standard \
	  | xargs grep -lsE "^#!/usr/bin/env bash|^# shellcheck shell=bash")"; \
	  echo "$$files" | xargs shellcheck; \
	  echo "lint-shell: $$(echo "$$files" | wc -l) scripts checked"'

test-down: ## Stop and remove the test containers (the test database lives in memory)
	$(COMPOSE) --profile test down --remove-orphans

# The request goes from inside the web container to its own nginx, which proxies it to
# the api. It uses the busybox wget of the nginx image, so it needs no toolbox image
# (D-17). wget exits non-zero on a 503 and when the web container is not running
# (checked locally, D-17), so the loop retries and then fails.
status: ## Ask the running stack for /api/status through nginx, from inside the web container
	@for attempt in 1 2 3 4 5; do \
	  if $(COMPOSE) exec -T web wget -q -O - http://127.0.0.1:8080/api/status; then exit 0; fi; \
	  if ((attempt < 5)); then sleep 2; fi; \
	done; \
	echo "status: no 2xx answer from /api/status through nginx after 5 attempts" >&2; \
	exit 1

# The developer tools (D-28, NFR-OPS-07), against the running stack, from inside the
# containers, so the host needs no curl or psql: Swagger UI's page and the document,
# served unchanged from the repo's file; the api through Swagger UI's proxy; and
# Postgres through db-proxy. That both publish on 127.0.0.1 only is checked in
# compose.yaml by the shell tests.
devtools-check: ## Check the running devtools: Swagger UI, its proxy to the api, the database proxy
	$(COMPOSE) --profile devtools exec -T api-docs sh -c \
	  'wget -q -O - http://127.0.0.1:8080/openapi.yaml | cmp - /srv/spec/openapi.yaml'
	$(COMPOSE) --profile devtools exec -T api-docs wget -q -O /dev/null http://127.0.0.1:8080/
	$(COMPOSE) --profile devtools exec -T api-docs wget -q -O - http://127.0.0.1:8080/api/status
	@echo
	$(COMPOSE) --profile devtools exec -T api-docs wget -q -O - http://127.0.0.1:8080/healthz
	$(COMPOSE) exec -T db pg_isready -h db-proxy -p 5432

trace: tools-image ## Every SPEC ID is proven or listed in README "Not done"
	$(TOOLS) scripts/trace-check

security: gitleaks govulncheck npm-audit trivy ## Secret scan, dependency and image vulnerability checks

# The tree scan skips the local env files that git ignores, where the real key lives
# (tools/gitleaks-tree.toml); the history scan keeps the default rules.
gitleaks: tools-image ## gitleaks over the working tree (ai-sessions/ included) and the git history
	$(TOOLS) gitleaks dir --no-banner --redact --config tools/gitleaks-tree.toml .
	$(TOOLS) gitleaks git --no-banner --redact .

govulncheck: tools-image ## Known vulnerabilities in the Go code paths and modules
	$(GO) govulncheck ./...

npm-audit: web-image ## Known vulnerabilities in the web dependencies, high and above
	$(WEB) npm audit --audit-level=high

e2e: ## Playwright against the running stack (start it with `docker compose up`) (TEST)
	$(COMPOSE) --profile test build --quiet e2e
	$(COMPOSE) --profile test run --rm e2e $(if $(TEST),npx playwright test -g '$(value TEST)')

# The README images (A-33, NFR-OPS-04): the screenshot test runs against the running
# stack and writes every baseline anew into web/e2e/screenshots, mounted into the e2e
# container, whether or not it changed beyond the comparison's tolerance (a change of a
# few words can stay under it). It runs as the host user, so the files it writes are
# the user's. CI compares on linux/amd64, so run it on such a machine (Linux, WSL, an
# Intel Mac): the image runs as arm64 on Apple Silicon, where fonts can render apart.
screenshots: ## Rewrite the README screenshots against the running stack (on linux/amd64)
	$(COMPOSE) --profile test build --quiet e2e
	$(COMPOSE) --profile test run --rm --user "$$(id -u):$$(id -g)" -e HOME=/tmp \
	  -e UPDATE_SCREENSHOTS=1 -v "$(CURDIR)/web/e2e/screenshots:/app/e2e/screenshots" \
	  e2e npx playwright test screenshots.spec.ts --update-snapshots=all --output /tmp/test-results

# The README demo (NFR-OPS-09, D-30): `make demo` records the sample brief on the
# running stack, from the brief to the completed send, into .demo/ (git ignores it), then
# makes docs/media/demo.gif from it. It uses the LLM the stack runs and prints which. On
# the real Claude API a take costs a few cents, and each take leaves a real campaign and
# its sends to the mock provider in the database. `make demo-gif` makes the GIF again from
# the last recording, with no LLM call. Neither is in CI or in verify. They run as the
# host user, so the files they write are the user's.
DEMO := $(COMPOSE) --profile demo run --rm --user "$$(id -u):$$(id -g)" -e HOME=/tmp demo

demo: ## Record the README demo GIF on the running stack, with its LLM (not in CI)
	$(COMPOSE) --profile demo build --quiet demo
	mkdir -p .demo docs/media
	$(DEMO) node demo/record.ts
	$(DEMO) node demo/encode.ts

demo-gif: ## Make the README demo GIF again from the last recording, with no LLM call
	$(COMPOSE) --profile demo build --quiet demo
	mkdir -p docs/media
	$(DEMO) node demo/encode.ts

# The eval (EVAL-01) calls the real Claude API, so it spends money: it needs the key in
# the environment compose reads and YES=1, and without YES it only prints the plan and
# the estimate. It is in no other target and not in CI (README, Eval). The variables are
# its options; phase 1 is the default run.
MODELS ?= claude-haiku-5-5 claude-sonnet-5-5 claude-opus-5-5
EFFORTS ?= default
REPEAT ?= 1
CASES ?= all
CALLS ?= audience content
SMS_PROMPT ?=
EVAL_MAX_USD ?= 5
LABEL ?=
YES ?=
EVAL := $(COMPOSE) --profile eval run --rm --build --user "$$(id -u):$$(id -g)" eval

eval: ## Real Claude API, spends money: compare models and efforts (EVAL-01); YES=1 runs it
	$(EVAL) run -models "$(MODELS)" -efforts "$(EFFORTS)" -repeat "$(REPEAT)" -cases "$(CASES)" \
	  -calls "$(CALLS)" -sms-prompt "$(SMS_PROMPT)" -max-usd "$(EVAL_MAX_USD)" -label "$(LABEL)" \
	  -commit "$$(git rev-parse --short HEAD)$$(test -z "$$(git status --porcelain -- backend)" || echo -dirty)" \
	  $(if $(filter 1,$(YES)),-yes,)

eval-report: ## Grade a recorded eval run again, with no API call: RUN=eval/results/<file>.jsonl
	@test -n "$(RUN)" || { echo "eval-report: give RUN=eval/results/<date>-<label>.jsonl" >&2; exit 1; }
	$(EVAL) report -run "/$(RUN)"

# The smoke run: a fresh stack, the API happy path through nginx, the developer tools
# started on demand, the browser test, then down. The stack is stopped even when a check
# fails, the devtools with it (a plain `down` leaves a profile's services running); the
# data volume is kept.
smoke: ## Compose up, API happy path, the devtools, e2e, down
	trap '$(COMPOSE) --profile devtools down' EXIT; \
	  $(COMPOSE) up --build --detach --wait --wait-timeout 300 && \
	  $(MAKE) --no-print-directory status && \
	  $(COMPOSE) --profile devtools up --build --detach --wait --wait-timeout 120 api-docs db-proxy && \
	  $(MAKE) --no-print-directory devtools-check && \
	  $(MAKE) --no-print-directory e2e

# HIGH and CRITICAL findings fail, unless .trivyignore.yaml limits one to a path with a
# reason and an expiry date; after that date the finding counts again.
# Trivy (tools/trivy/Dockerfile, pinned by digest) gets the images as saved tar files
# mounted read-only, never the Docker socket.
trivy: ## Scan every image compose runs for known vulnerabilities (Trivy)
	$(COMPOSE) build --quiet api web db
	$(COMPOSE) --profile devtools build --quiet api-docs
	$(COMPOSE) --profile test build --quiet trivy
	dir="$$(mktemp -d)"; trap 'rm -rf "$$dir"' EXIT; \
	for image in $(SCAN_IMAGES); do \
	  name="$${image%%:*}"; \
	  docker image save -o "$$dir/$$name.tar" "$$image" || exit 1; \
	  echo "trivy: $$image"; \
	  $(COMPOSE) --profile test run --rm -v "$$dir:/scan:ro" trivy image --quiet --input "/scan/$$name.tar" \
	    --severity HIGH,CRITICAL --exit-code 1 --ignorefile /config/.trivyignore.yaml --show-suppressed \
	    || exit 1; \
	done
