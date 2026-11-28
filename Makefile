# Every target runs in containers, so the host needs only Docker (with compose v2),
# make and git (NFR-OPS-03).
SHELL := bash
.SHELLFLAGS := -eu -o pipefail -c
.DEFAULT_GOAL := help

COMPOSE ?= docker compose
TOOLS := $(COMPOSE) --profile test run --rm tools
GO := $(COMPOSE) --profile test run --rm -w /src/backend tools
WEB := $(COMPOSE) --profile test run --rm web-dev

.PHONY: help tools-image web-image test test-go test-web test-shell lint lint-go lint-web lint-shell typecheck trace security gitleaks npm-audit test-down status

help: ## List the targets
	@grep -E '^[a-z-]+:.*## ' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  %-12s %s\n", $$1, $$2}'

tools-image:
	@$(COMPOSE) --profile test build --quiet tools

web-image:
	@$(COMPOSE) --profile test build --quiet web-dev

test: test-go test-web test-shell ## Run every test, in containers

test-go: tools-image ## Go tests with the race detector, on the mock LLM and no API key
	@$(COMPOSE) --profile test up --detach --wait --quiet-pull test-db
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

security: gitleaks npm-audit ## Secret scan and dependency vulnerability checks

gitleaks: tools-image ## gitleaks over the working tree (ai-sessions/ included) and the git history
	$(TOOLS) gitleaks dir --no-banner --redact .
	$(TOOLS) gitleaks git --no-banner --redact .

npm-audit: web-image ## Known vulnerabilities in the web dependencies, high and above
	$(WEB) npm audit --audit-level=high
