# Tests for the CI workflow in .github/workflows/ci.yml.
# shellcheck shell=bash

ci="$REPO_ROOT/.github/workflows/ci.yml"

# job_block prints the lines of one job, from its "  name:" line to the next job.
job_block() {
  awk -v job="$1" '
    /^jobs:/ { in_jobs = 1; next }
    in_jobs && /^[^ #]/ { in_jobs = 0 }
    in_jobs && /^  [A-Za-z0-9_-]+:/ { current = $1; sub(/:$/, "", current) }
    in_jobs && current == job { print }
  ' "$ci"
}

# Covers: DEL-07
test_ci_has_the_required_jobs() {
  local job
  for job in lint test security image-scan trace readme-smoke; do
    [[ -n "$(job_block "$job")" ]] || fail "ci.yml has no '$job' job"
  done
  assert_contains "$(job_block lint)" "run: make lint typecheck"
  assert_contains "$(job_block test)" "run: make test"
  assert_contains "$(job_block security)" "make gitleaks"
  assert_contains "$(job_block security)" "make npm-audit"
  assert_contains "$(job_block security)" "make govulncheck"
  assert_contains "$(job_block security)" "scripts/scrub-sessions --check ai-sessions/"
  assert_contains "$(job_block image-scan)" "run: make trivy"
  assert_contains "$(job_block trace)" "run: make trace"
  assert_contains "$(job_block readme-smoke)" "scripts/readme-commands --run README.md"
}

# Covers: DEL-07
test_ci_actions_pinned_by_sha() {
  local uses bad
  uses="$(grep -E '^[[:space:]-]*uses:' "$ci" || true)"
  [[ -n "$uses" ]] || fail "ci.yml has no uses: lines"
  bad="$(grep -vE 'uses: [A-Za-z0-9_.-]+/[A-Za-z0-9_./-]+@[0-9a-f]{40}( +# .*)?$' <<<"$uses" || true)"
  [[ -z "$bad" ]] || fail "every uses: must be pinned to a 40-character commit SHA:" "$bad"
}

# Covers: DEL-07
test_ci_permissions_read_only() {
  local top
  # The top-level block is exactly "permissions:" followed by "  contents: read".
  top="$(awk '/^permissions:/ { print; getline; print; getline; print }' "$ci")"
  assert_eq $'permissions:\n  contents: read' "$top" "the top-level permissions must be contents: read only"
  if grep -nE '(:[[:space:]]*write|write-all|read-all)' "$ci"; then
    fail "ci.yml grants a write or blanket permission"
  fi
  [[ "$(grep -c 'permissions:' "$ci")" == 1 ]] || fail "no job may override the top-level permissions"
}

# Covers: DEL-07, NFR-TST-01
test_ci_uses_no_secrets() {
  if grep -nE 'secrets\.|secrets\[|GITHUB_TOKEN|github\.token|ANTHROPIC_API_KEY' "$ci"; then
    fail "ci.yml must not use secrets, tokens or an API key"
  fi
  # The checkout token is not left behind in .git/config either.
  local checkouts no_persist
  checkouts="$(grep -c 'uses: actions/checkout@' "$ci")"
  no_persist="$(grep -c 'persist-credentials: false' "$ci")"
  assert_eq "$checkouts" "$no_persist" "every checkout must set persist-credentials: false"
}

# Covers: NFR-OPS-03
test_ci_test_and_smoke_jobs_use_no_toolchain_setup() {
  local job block
  for job in test readme-smoke; do
    block="$(job_block "$job")"
    [[ -n "$block" ]] || fail "ci.yml has no '$job' job"
    if grep -nE 'uses: [^@]*/setup-|setup-go|setup-node|setup-python' <<<"$block"; then
      fail "the $job job must use only Docker, make and git"
    fi
  done
}

# Covers: DEL-07
test_ci_compose_override_only_adds_cache_mounts() {
  local override="$REPO_ROOT/compose.ci.yaml" bad target
  [[ -f "$override" ]] || fail "missing compose.ci.yaml"
  # Every line that is not blank or a comment is one of these. Anything else (an
  # environment, a port, a command, a build, another service) changes what CI runs.
  bad="$(grep -vE '^[[:space:]]*(#.*)?$' "$override" | grep -vE \
    -e '^services:$' \
    -e '^  tools:$' \
    -e '^    volumes:$' \
    -e '^      - \$\{CI_CACHE_DIR:\?[^}]*\}/[a-z-]+:(/go/pkg/mod|/root/\.cache/go-build|/root/\.cache/golangci-lint)$' \
    || true)"
  [[ -z "$bad" ]] || fail "compose.ci.yaml may only replace the toolbox's cache mounts:" "$bad"
  for target in /go/pkg/mod /root/.cache/go-build /root/.cache/golangci-lint; do
    grep -qE ":$target\$" "$override" || fail "compose.ci.yaml does not mount $target"
    # compose.yaml mounts the same path, so the override replaces a mount, never adds one.
    grep -qE "^      - [a-z-]+:$target\$" "$REPO_ROOT/compose.yaml" ||
      fail "compose.yaml has no named volume at $target for the override to replace"
  done
}

# Covers: DEL-07, NFR-OPS-01
test_ci_readme_smoke_runs_without_overrides_or_caches() {
  local job
  [[ -n "$(job_block readme-smoke)" ]] || fail "ci.yml has no readme-smoke job"
  # readme-smoke proves the clean-clone start (NFR-OPS-01): no override, no cache.
  # security, image-scan and trace have no Go caches, so they do not need the override;
  # image-scan builds the runtime images it scans as a clean clone would.
  for job in readme-smoke security image-scan trace; do
    # actions/cache[@/] also catches actions/cache/restore and actions/cache/save.
    if grep -nE 'COMPOSE_FILE|compose\.ci\.yaml|CI_CACHE_DIR|actions/cache[@/]|cache-from|cache_from|cache-to|cache_to' \
      <<<"$(job_block "$job")"; then
      fail "the $job job must use no compose override and no cache (D-17)"
    fi
  done
  # Nothing above the jobs sets them for every job at once.
  if awk '/^jobs:/ { exit } { print }' "$ci" | grep -nE 'COMPOSE_FILE|CI_CACHE_DIR'; then
    fail "COMPOSE_FILE and CI_CACHE_DIR must be set per step, never for the whole workflow"
  fi
  # The two jobs that do use it set both on the step that runs make.
  for job in lint test; do
    assert_contains "$(job_block "$job")" "COMPOSE_FILE: compose.yaml:compose.ci.yaml"
    # shellcheck disable=SC2016 # a literal GitHub expression, not a shell one
    assert_contains "$(job_block "$job")" 'CI_CACHE_DIR: ${{ runner.temp }}/ci-cache'
  done
}
