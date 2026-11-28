# Every target runs in containers, so the host needs only Docker (with compose v2),
# make and git (NFR-OPS-03).
SHELL := bash
.SHELLFLAGS := -eu -o pipefail -c
.DEFAULT_GOAL := help

COMPOSE ?= docker compose
TOOLS := $(COMPOSE) --profile test run --rm tools

.PHONY: help tools-image test test-shell lint lint-shell trace security gitleaks

help: ## List the targets
	@grep -E '^[a-z-]+:.*## ' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  %-12s %s\n", $$1, $$2}'

tools-image:
	@$(COMPOSE) --profile test build --quiet tools

test: test-shell ## Run every test, in containers

test-shell: tools-image ## Shell tests: scripts, hooks, CI and Claude settings
	$(TOOLS) scripts/test/run.sh

lint: lint-shell ## Run every linter, in containers

trace: tools-image ## Every SPEC ID is proven or listed in README "Not done"
	$(TOOLS) scripts/trace-check

security: gitleaks ## Secret scan and dependency vulnerability checks

gitleaks: tools-image ## gitleaks over the working tree (ai-sessions/ included) and the git history
	$(TOOLS) gitleaks dir --no-banner --redact .
	$(TOOLS) gitleaks git --no-banner --redact .

lint-shell: tools-image ## shellcheck over every shell script in the repo
	$(TOOLS) bash -euo pipefail -c 'files="$$(git ls-files --cached --others --exclude-standard \
	  | xargs grep -lsE "^#!/usr/bin/env bash|^# shellcheck shell=bash")"; \
	  echo "$$files" | xargs shellcheck; \
	  echo "lint-shell: $$(echo "$$files" | wc -l) scripts checked"'
