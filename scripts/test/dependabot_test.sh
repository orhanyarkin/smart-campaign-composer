# Tests for .github/dependabot.yml.
# shellcheck shell=bash

dependabot="$REPO_ROOT/.github/dependabot.yml"

# covered file: prints "ecosystem<TAB>directory" for every directory an update covers.
covered() {
  awk '
    /^  - package-ecosystem:/ { eco = $3; in_dirs = 0; next }
    /^    directory:/ { print eco "\t" $2; in_dirs = 0; next }
    /^    directories:/ { in_dirs = 1; next }
    in_dirs && /^      - / { print eco "\t" $2; next }
    /^    [a-z-]+:/ { in_dirs = 0 }
  ' "$1"
}

# repo_dirs pattern: the directories, as "/dir" ("/" for the root), that hold a tracked
# or new file whose name matches pattern.
repo_dirs() {
  git -C "$REPO_ROOT" ls-files --cached --others --exclude-standard |
    grep -E "$1" | grep -v node_modules | xargs -r -n1 dirname | sort -u |
    sed -e 's|^\.$||' -e 's|^|/|'
}

# check_coverage file: fails unless Go, npm, Actions and every Dockerfile are covered.
check_coverage() {
  local list dir
  list="$(covered "$1")"
  while IFS= read -r dir; do
    grep -qxF "gomod	$dir" <<<"$list" || fail "no gomod update for $dir"
  done < <(repo_dirs '(^|/)go\.mod$')
  while IFS= read -r dir; do
    grep -qxF "npm	$dir" <<<"$list" || fail "no npm update for $dir"
  done < <(repo_dirs '(^|/)package\.json$')
  while IFS= read -r dir; do
    grep -qxF "docker	$dir" <<<"$list" || fail "no docker update for the Dockerfile in $dir"
  done < <(repo_dirs '(^|/)Dockerfile$')
  grep -qxF "github-actions	/" <<<"$list" || fail "no github-actions update for /"
}

# Covers: NFR-SEC-08
test_dependabot_covers_every_ecosystem_and_dockerfile() {
  [[ -f "$dependabot" ]] || fail "missing $dependabot"
  assert_contains "$(<"$dependabot")" "version: 2"
  check_coverage "$dependabot"
  # Every update has a schedule.
  local entries schedules
  entries="$(grep -c '^  - package-ecosystem:' "$dependabot")"
  schedules="$(grep -c '^      interval: \(daily\|weekly\|monthly\)$' "$dependabot")"
  assert_eq "$entries" "$schedules" "every update needs a daily, weekly or monthly schedule"

  # The check itself catches a Dockerfile directory that is left out.
  new_temp_dir
  grep -v '^      - /db$' "$dependabot" >"$TEST_TMP/dependabot.yml"
  assert_status 1 check_coverage "$TEST_TMP/dependabot.yml"
  assert_contains "$OUTPUT" "no docker update for the Dockerfile in /db"
}

# Covers: NFR-SEC-08
test_dependabot_ignores_the_majors_d11_rules_out() {
  local npm_block
  npm_block="$(awk '/^  - package-ecosystem: npm$/ { on = 1; print; next } /^  - / { on = 0 } on' "$dependabot")"
  local dep
  for dep in vue-router typescript; do
    grep -A1 -E "^      - dependency-name: $dep$" <<<"$npm_block" |
      grep -qF 'update-types: ["version-update:semver-major"]' ||
      fail "the npm updates must ignore $dep major versions (D-11)"
  done
}
