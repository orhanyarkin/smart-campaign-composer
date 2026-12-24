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

# Covers: NFR-SEC-08, NFR-OPS-07
test_dependabot_covers_every_ecosystem_and_dockerfile() {
  [[ -f "$dependabot" ]] || fail "missing $dependabot"
  assert_contains "$(<"$dependabot")" "version: 2"
  check_coverage "$dependabot"
  # Every update runs monthly, as NFR-SEC-08 asks.
  local entries schedules
  entries="$(grep -c '^  - package-ecosystem:' "$dependabot")"
  schedules="$(grep -c '^      interval: monthly$' "$dependabot")"
  assert_eq "$entries" "$schedules" "every update needs a monthly schedule"

  # The check itself catches a Dockerfile directory that is left out.
  new_temp_dir
  grep -v '^      - /db$' "$dependabot" >"$TEST_TMP/dependabot.yml"
  assert_status 1 check_coverage "$TEST_TMP/dependabot.yml"
  assert_contains "$OUTPUT" "no docker update for the Dockerfile in /db"
}

# ecosystem_block name file: prints the update entry of one package ecosystem.
ecosystem_block() {
  awk -v eco="$1" '$0 == "  - package-ecosystem: " eco { on = 1; print; next } /^  - / { on = 0 } on' "$2"
}

# one_group_each file: fails unless every ecosystem has one entry with one group, which
# takes every dependency's minor and patch version updates and leaves the majors out.
one_group_each() {
  local eco block groups
  for eco in gomod npm github-actions docker; do
    assert_eq 1 "$(grep -c "^  - package-ecosystem: $eco$" "$1")" "$eco needs exactly one update entry"
    block="$(ecosystem_block "$eco" "$1")"
    # The group's lines, without its name.
    groups="$(awk '/^    groups:/ { on = 1; next } !/^      / { on = 0 } on' <<<"$block" |
      grep -vE '^      [a-z-]+:$')" || fail "$eco needs a group"
    assert_eq '        applies-to: version-updates
        patterns: ["*"]
        update-types: ["minor", "patch"]' "$groups" "$eco needs one group of its minor and patch updates"
  done
}

# Covers: NFR-SEC-08
test_dependabot_groups_minor_and_patch_updates_per_ecosystem() {
  one_group_each "$dependabot"

  # The check itself fails when a group takes majors too, when an ecosystem has no group,
  # and when an ecosystem is split into two entries.
  new_temp_dir
  sed 's/update-types: \["minor", "patch"\]/update-types: ["major", "minor", "patch"]/' \
    "$dependabot" >"$TEST_TMP/majors.yml"
  assert_status 1 one_group_each "$TEST_TMP/majors.yml"
  assert_contains "$OUTPUT" "gomod needs one group of its minor and patch updates"
  sed '/^  - package-ecosystem: docker$/,$ { /^    groups:$/,/^        update-types:/d }' \
    "$dependabot" >"$TEST_TMP/no-group.yml"
  assert_status 1 one_group_each "$TEST_TMP/no-group.yml"
  assert_contains "$OUTPUT" "docker needs a group"
  { cat "$dependabot" && printf '  - package-ecosystem: docker\n    directory: /db\n'; } >"$TEST_TMP/split.yml"
  assert_status 1 one_group_each "$TEST_TMP/split.yml"
  assert_contains "$OUTPUT" "docker needs exactly one update entry"
}

# nginx_patch_only file: fails unless the docker updates ignore nginx minor and major
# versions, and only those.
nginx_patch_only() {
  local rule reason
  rule="$(ecosystem_block docker "$1" | grep -A1 -E '^      - dependency-name: nginx$' | tail -n +2)" ||
    fail "the docker updates must have an ignore rule for nginx (D-11)"
  assert_eq '        update-types: ["version-update:semver-major", "version-update:semver-minor"]' \
    "$rule" "nginx must get patch updates only, so it stays on the stable line (D-11)"
  reason="$(ecosystem_block docker "$1" | grep -B3 -E '^      - dependency-name: nginx$' | grep -E '^      #')"
  assert_contains "$reason" "stable line" "the nginx rule needs its reason in a comment above it"
}

# npm_majors_ignored file: fails unless the npm updates ignore the D-11 majors, each with
# its reason in a comment directly above the rule.
npm_majors_ignored() {
  local npm_block dep
  npm_block="$(ecosystem_block npm "$1")"
  for dep in vue-router typescript; do
    grep -A1 -E "^      - dependency-name: $dep$" <<<"$npm_block" |
      grep -qF 'update-types: ["version-update:semver-major"]' ||
      fail "the npm updates must ignore $dep major versions (D-11)"
    grep -B1 -E "^      - dependency-name: $dep$" <<<"$npm_block" | head -1 | grep -qE '^      #' ||
      fail "the $dep ignore rule needs its reason in a comment directly above it"
  done
}

# Covers: NFR-SEC-08
test_dependabot_ignores_the_majors_d11_rules_out() {
  npm_majors_ignored "$dependabot"

  # The check itself fails when the reason comments are gone.
  new_temp_dir
  grep -v '^      #' "$dependabot" >"$TEST_TMP/no-reason.yml"
  assert_status 1 npm_majors_ignored "$TEST_TMP/no-reason.yml"
  assert_contains "$OUTPUT" "ignore rule needs its reason"
}

# Covers: NFR-SEC-08
test_dependabot_proposes_only_patch_updates_for_nginx() {
  nginx_patch_only "$dependabot"

  # The check itself fails when the rule is missing or also ignores patches.
  new_temp_dir
  grep -v 'dependency-name: nginx' "$dependabot" >"$TEST_TMP/no-rule.yml"
  assert_status 1 nginx_patch_only "$TEST_TMP/no-rule.yml"
  sed 's/"version-update:semver-minor"\]/"version-update:semver-minor", "version-update:semver-patch"]/' \
    "$dependabot" >"$TEST_TMP/no-patch.yml"
  assert_status 1 nginx_patch_only "$TEST_TMP/no-patch.yml"
  assert_contains "$OUTPUT" "patch updates only"
  # ... and when the reason comments above the rules are gone.
  grep -v '^      #' "$dependabot" >"$TEST_TMP/no-reason.yml"
  assert_status 1 nginx_patch_only "$TEST_TMP/no-reason.yml"
  assert_contains "$OUTPUT" "needs its reason"
}
