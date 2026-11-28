# Tests for compose.yaml.
# shellcheck shell=bash

compose="$REPO_ROOT/compose.yaml"

# service_block prints the lines of one service, from "  name:" to the next service.
service_block() {
  awk -v svc="$1" '
    /^services:/ { in_services = 1; next }
    in_services && /^[^ #]/ { in_services = 0 }
    in_services && /^  [A-Za-z0-9_-]+:/ { current = $1; sub(/:$/, "", current) }
    in_services && current == svc { print }
  ' "$compose"
}

# Covers: NFR-TST-01
test_compose_test_profile_forces_mock_llm_without_key() {
  local tools
  tools="$(service_block tools)"
  [[ -n "$tools" ]] || fail "compose.yaml has no tools service"
  assert_contains "$tools" "profiles: [test]"
  # Literal values, not ${...}: the host environment and .env cannot reach the tests.
  assert_contains "$tools" 'ANTHROPIC_API_KEY: ""'
  assert_contains "$tools" "LLM_PROVIDER: mock"
  assert_contains "$tools" "APP_ENV: test"
  if grep -E '^\s+(ANTHROPIC_API_KEY|LLM_PROVIDER):.*\$\{' <<<"$tools"; then
    fail "the test profile must not take the LLM settings from the environment"
  fi
  # The repo is mounted read-only, so no test can change it.
  assert_contains "$tools" "- .:/src:ro"
}
