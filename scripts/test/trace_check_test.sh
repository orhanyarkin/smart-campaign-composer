# Tests for scripts/trace-check. Each test builds a small fixture repo in $TEST_TMP.
# Fixture shell tests are written with printf, so no line of this file looks like a
# test declaration to the real trace-check.
# shellcheck shell=bash

trace_check="$REPO_ROOT/scripts/trace-check"

# fixture_spec writes a spec with FR-AAA-01 (two named tests), FR-AAA-02 (a Proof)
# and FR-AUD-01 (a NFR-TST-02 validator ID).
fixture_spec() {
  mkdir -p "$TEST_TMP/docs"
  cat >"$TEST_TMP/docs/SPEC.md" <<'EOF'
# Spec
## 6. Functional requirements
**FR-AAA-01 Something with two tests.**
- Accept: it works.
- Tests: `TestThing_Works`, vitest
  `ThingPanel shows the thing`
- Code: `internal/thing`

**FR-AAA-02 Something with a proof.**
- Proof: `Makefile#-race`

**FR-AUD-01 A validator.**
- Tests: `TestRule_AcceptsGood`, `TestRule_RejectsBad`
EOF
}

fixture_readme() { # ID... listed as not done
  {
    printf '# Readme\n\n## Not done\n'
    local id
    for id in "$@"; do printf -- '- %s (planned: S1)\n' "$id"; done
    printf '\n## Sources\n'
  } >"$TEST_TMP/README.md"
}

fixture_go_test() { # file name covers
  mkdir -p "$(dirname "$TEST_TMP/$1")"
  {
    printf 'package thing\n\nimport "testing"\n\n'
    [[ -n "$3" ]] && printf '// Covers: %s\n' "$3"
    printf 'func %s(t *testing.T) {}\n\n' "$2"
  } >>"$TEST_TMP/$1"
}

fixture_vitest() { # file name covers
  mkdir -p "$(dirname "$TEST_TMP/$1")"
  printf "// Covers: %s\nit('%s', () => {})\n" "$3" "$2" >>"$TEST_TMP/$1"
}

fixture_full_coverage() {
  fixture_spec
  printf 'test:\n\tgo test -race ./...\n' >"$TEST_TMP/Makefile"
  fixture_go_test backend/thing_test.go TestThing_Works FR-AAA-01
  fixture_vitest web/src/ThingPanel.test.ts 'ThingPanel shows the thing' FR-AAA-01
  fixture_go_test backend/rule_test.go TestRule_AcceptsGood FR-AUD-01
  fixture_go_test backend/rule_test.go TestRule_RejectsBad FR-AUD-01
}

# Covers: NFR-TST-04
test_trace_check_passes_when_every_id_is_proven() {
  new_temp_dir
  fixture_full_coverage
  fixture_readme
  assert_status 0 "$trace_check" --root "$TEST_TMP"
  assert_contains "$OUTPUT" "3 IDs, 3 proven"
}

# Covers: NFR-TST-04
test_trace_check_fails_on_id_without_test_or_proof() {
  new_temp_dir
  fixture_full_coverage
  rm "$TEST_TMP/web/src/ThingPanel.test.ts" "$TEST_TMP/backend/thing_test.go"
  fixture_readme
  assert_status 1 "$trace_check" --root "$TEST_TMP"
  assert_contains "$OUTPUT" "error: FR-AAA-01: missing test TestThing_Works"
}

# Covers: NFR-TST-04
test_trace_check_requires_every_named_test() {
  new_temp_dir
  fixture_full_coverage
  rm "$TEST_TMP/web/src/ThingPanel.test.ts"
  fixture_readme
  assert_status 1 "$trace_check" --root "$TEST_TMP"
  assert_contains "$OUTPUT" "error: FR-AAA-01: missing test ThingPanel shows the thing"
  assert_not_contains "$OUTPUT" "missing test TestThing_Works"
}

# Covers: NFR-TST-04
test_trace_check_requires_covers_for_the_named_id() {
  new_temp_dir
  fixture_full_coverage
  rm "$TEST_TMP/backend/thing_test.go"
  fixture_go_test backend/thing_test.go TestThing_Works FR-AAA-02
  fixture_readme
  assert_status 1 "$trace_check" --root "$TEST_TMP"
  assert_contains "$OUTPUT" "error: FR-AAA-01: missing test TestThing_Works"
}

# Covers: NFR-TST-04
test_trace_check_accepts_id_listed_in_not_done() {
  new_temp_dir
  fixture_spec
  printf 'test:\n\tgo test -race ./...\n' >"$TEST_TMP/Makefile"
  fixture_readme FR-AAA-01 FR-AUD-01
  assert_status 0 "$trace_check" --root "$TEST_TMP"
  assert_contains "$OUTPUT" "1 proven, 2 listed as not done"
}

# Covers: NFR-TST-04
test_trace_check_checks_proof_marker_not_just_file() {
  new_temp_dir
  fixture_full_coverage
  printf 'test:\n\tgo test ./...\n' >"$TEST_TMP/Makefile"
  fixture_readme
  assert_status 1 "$trace_check" --root "$TEST_TMP"
  assert_contains "$OUTPUT" "error: FR-AAA-02: proof Makefile#-race does not hold (missing-marker)"
  rm "$TEST_TMP/Makefile"
  assert_status 1 "$trace_check" --root "$TEST_TMP"
  assert_contains "$OUTPUT" "(missing-file)"
}

# Covers: NFR-TST-04
test_trace_check_fails_on_unknown_id_in_covers() {
  new_temp_dir
  fixture_full_coverage
  fixture_go_test backend/extra_test.go TestExtra_Thing FR-ZZZ-09
  fixture_readme
  assert_status 1 "$trace_check" --root "$TEST_TMP"
  assert_contains "$OUTPUT" 'test "TestExtra_Thing" cites unknown ID FR-ZZZ-09'
}

# Covers: NFR-TST-04
# A Go fuzz target counts as a test: named in the spec it proves its ID, and it fails
# like any test when its comment does not cite an ID.
test_trace_check_counts_go_fuzz_targets() {
  new_temp_dir
  fixture_full_coverage
  # shellcheck disable=SC2016 # the backticks are SPEC text, not a command
  sed -i 's/`TestThing_Works`/`TestThing_Works`, `FuzzThing_Holds`/' "$TEST_TMP/docs/SPEC.md"
  fixture_readme
  assert_status 1 "$trace_check" --root "$TEST_TMP"
  assert_contains "$OUTPUT" 'FuzzThing_Holds'

  fixture_go_test backend/thing_test.go FuzzThing_Holds FR-AAA-01
  assert_status 0 "$trace_check" --root "$TEST_TMP"

  fixture_go_test backend/extra_test.go FuzzExtra_NoCovers ""
  assert_status 1 "$trace_check" --root "$TEST_TMP"
  assert_contains "$OUTPUT" 'test "FuzzExtra_NoCovers" has no Covers: comment'
}

# Covers: NFR-TST-04
test_trace_check_fails_on_test_without_covers() {
  new_temp_dir
  fixture_full_coverage
  fixture_go_test backend/extra_test.go TestExtra_NoCovers ""
  mkdir -p "$TEST_TMP/scripts/test"
  printf '%s\n' '# Covers: FR-AAA-02' "test_""covered() { :; }" '' "test_""uncovered() { :; }" \
    >"$TEST_TMP/scripts/test/x_test.sh"
  fixture_readme
  assert_status 1 "$trace_check" --root "$TEST_TMP"
  assert_contains "$OUTPUT" 'test "TestExtra_NoCovers" has no Covers: comment'
  assert_contains "$OUTPUT" 'test "test_uncovered" has no Covers: comment'
  assert_not_contains "$OUTPUT" 'test "test_covered"'
}

# Covers: NFR-TST-04
test_trace_check_fails_on_unknown_id_in_not_done() {
  new_temp_dir
  fixture_full_coverage
  fixture_readme FR-ZZZ-01
  assert_status 1 "$trace_check" --root "$TEST_TMP"
  assert_contains "$OUTPUT" '"Not done" names unknown ID FR-ZZZ-01'
}

# Covers: NFR-TST-04
test_trace_check_reports_listed_id_that_already_passes() {
  new_temp_dir
  fixture_full_coverage
  fixture_readme FR-AAA-02
  assert_status 0 "$trace_check" --root "$TEST_TMP"
  assert_contains "$OUTPUT" 'info: FR-AAA-02 is listed in "Not done" but every check holds'
}

# Covers: NFR-TST-02, NFR-TST-04
test_trace_check_requires_accepts_and_rejects_for_validator_ids() {
  new_temp_dir
  fixture_full_coverage
  # The spec names only the Accepts test, so only the Rejects rule can fail.
  # shellcheck disable=SC2016 # the backticks are Markdown, not a command substitution
  sed -i 's/, `TestRule_RejectsBad`//' "$TEST_TMP/docs/SPEC.md"
  : >"$TEST_TMP/backend/rule_test.go"
  fixture_go_test backend/rule_test.go TestRule_AcceptsGood FR-AUD-01
  fixture_readme
  assert_status 1 "$trace_check" --root "$TEST_TMP"
  assert_contains "$OUTPUT" "error: FR-AUD-01: NFR-TST-02 needs a Rejects test"
}

# Covers: NFR-TST-04
test_trace_check_requires_a_covers_test_when_the_spec_names_none() {
  new_temp_dir
  fixture_full_coverage
  printf '\n**FR-AAA-03 Something that names no test and no proof.**\n- Accept: it works.\n' \
    >>"$TEST_TMP/docs/SPEC.md"
  fixture_readme
  assert_status 1 "$trace_check" --root "$TEST_TMP"
  assert_contains "$OUTPUT" "error: FR-AAA-03: no test carries Covers: FR-AAA-03"

  # Any test that carries Covers: for it is enough.
  fixture_go_test backend/extra_test.go TestExtra_CoversIt FR-AAA-03
  assert_status 0 "$trace_check" --root "$TEST_TMP"
  assert_contains "$OUTPUT" "4 IDs, 4 proven"
}

# Covers: NFR-TST-04
test_trace_check_does_not_count_skipped_tests() {
  new_temp_dir
  fixture_full_coverage
  fixture_readme
  local file="$TEST_TMP/web/src/ThingPanel.test.ts" form
  for form in it.skip test.skip it.todo; do
    printf "// Covers: FR-AAA-01\n%s('ThingPanel shows the thing', () => {})\n" "$form" >"$file"
    assert_status 1 "$trace_check" --root "$TEST_TMP"
    assert_contains "$OUTPUT" "error: FR-AAA-01: missing test ThingPanel shows the thing"
  done
  # it.only and it.fails still run, so they still count.
  for form in it.only it.fails; do
    printf "// Covers: FR-AAA-01\n%s('ThingPanel shows the thing', () => {})\n" "$form" >"$file"
    assert_status 0 "$trace_check" --root "$TEST_TMP"
  done
  # A skipped describe block would hide every test inside it, so it is an error.
  for form in describe.skip test.describe.skip; do
    printf "%s('ThingPanel', () => {\n  // Covers: FR-AAA-01\n  it('ThingPanel shows the thing', () => {})\n})\n" \
      "$form" >"$file"
    assert_status 1 "$trace_check" --root "$TEST_TMP"
    assert_contains "$OUTPUT" "ThingPanel.test.ts:1: describe.skip hides every test in its block"
  done
}

# Covers: NFR-TST-04
test_trace_check_passes_on_this_repo() {
  assert_status 0 "$trace_check"
}
