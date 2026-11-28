# Every target runs in containers, so the host needs only Docker (with compose v2),
# make and git (NFR-OPS-03).
SHELL := bash
.SHELLFLAGS := -eu -o pipefail -c
.DEFAULT_GOAL := help

COMPOSE ?= docker compose
TOOLS := $(COMPOSE) --profile test run --rm tools
GO := $(COMPOSE) --profile test run --rm -w /src/backend tools
WEB := $(COMPOSE) --profile test run --rm web-dev
# Trivy, pinned by digest. It gets the images as saved tar files mounted read-only, never
# the Docker socket (NFR-SEC-07).
TRIVY_IMAGE := aquasec/trivy:0.76.2@sha256:8f6bb947dbc528902e11f2f5be52f7b519f6a39d5d148f41166f2040499768fb
# Every image compose runs outside the test profile.
SCAN_IMAGES := scc-backend:local scc-web:local scc-db:local

.PHONY: help tools-image web-image test test-go test-web test-shell lint lint-go lint-web lint-shell typecheck trace security gitleaks npm-audit govulncheck trivy test-down status e2e smoke verify

verify: lint typecheck test trace smoke ## Run before saying a task is done: everything CI checks

help: ## List the targets
	@grep -E '^[a-z-]+:.*## ' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  %-12s %s\n", $$1, $$2}'

tools-image:
	@$(COMPOSE) --profile test build --quiet tools

web-image:
	@$(COMPOSE) --profile test build --quiet web-dev

test: test-go test-web test-shell ## Run every test, in containers

test-go: tools-image ## Go tests with the race detector, on the mock LLM and no API key
	@$(COMPOSE) --profile test up --build --detach --wait --quiet-pull test-db
	$(GO) go test -race -count=1 ./...

test-web: web-image ## vitest with jsdom
	$(WEB) npm test

test-shell: tools-image ## Shell tests: scripts, hooks, CI and Claude settings
	$(TOOLS) scripts/test/run.sh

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

status: tools-image ## Ask the running stack for /api/status through nginx, from a container on the compose network
	$(TOOLS) curl -fsS --retry 5 --retry-connrefused --retry-delay 2 http://web:8080/api/status

trace: tools-image ## Every SPEC ID is proven or listed in README "Not done"
	$(TOOLS) scripts/trace-check

security: gitleaks govulncheck npm-audit trivy ## Secret scan, dependency and image vulnerability checks

gitleaks: tools-image ## gitleaks over the working tree (ai-sessions/ included) and the git history
	$(TOOLS) gitleaks dir --no-banner --redact .
	$(TOOLS) gitleaks git --no-banner --redact .

govulncheck: tools-image ## Known vulnerabilities in the Go code paths and modules
	$(GO) govulncheck ./...

npm-audit: web-image ## Known vulnerabilities in the web dependencies, high and above
	$(WEB) npm audit --audit-level=high

e2e: ## Playwright against the running stack (start it with `docker compose up`)
	$(COMPOSE) --profile test build --quiet e2e
	$(COMPOSE) --profile test run --rm e2e

# The smoke run: a fresh stack, the API happy path through nginx, the browser test, then
# down. The stack is stopped even when a check fails; the data volume is kept.
smoke: tools-image ## Compose up, API happy path, e2e, down
	trap '$(COMPOSE) down' EXIT; \
	  $(COMPOSE) up --build --detach --wait --wait-timeout 300 && \
	  $(MAKE) --no-print-directory status && \
	  $(MAKE) --no-print-directory e2e

# HIGH and CRITICAL findings fail, unless .trivyignore.yaml limits one to a path with a
# reason and an expiry date; after that date the finding counts again.
trivy: ## Scan every image compose runs for known vulnerabilities (Trivy)
	$(COMPOSE) build --quiet api web db
	dir="$$(mktemp -d)"; trap 'rm -rf "$$dir"' EXIT; \
	for image in $(SCAN_IMAGES); do \
	  name="$${image%%:*}"; \
	  docker image save -o "$$dir/$$name.tar" "$$image"; \
	  echo "trivy: $$image"; \
	  docker run --rm -v "$$dir:/scan:ro" -v "$(CURDIR)/.trivyignore.yaml:/config/.trivyignore.yaml:ro" \
	    -v scc-trivy-cache:/root/.cache/trivy $(TRIVY_IMAGE) image --quiet --input "/scan/$$name.tar" \
	    --severity HIGH,CRITICAL --exit-code 1 --ignorefile /config/.trivyignore.yaml --show-suppressed \
	    || exit 1; \
	done
