# Tests for scripts/readme-commands, which runs every `sh` block of the README in CI.
# Fixture READMEs, marker files and logs live in $TEST_TMP, never in the repo. Blocks
# prove that they ran (or did not) by creating a marker file.
# shellcheck shell=bash

readme_commands="$REPO_ROOT/scripts/readme-commands"

# write_readme: stores stdin as $TEST_TMP/README.md, with @TMP@ replaced by $TEST_TMP.
write_readme() {
  sed "s|@TMP@|$TEST_TMP|g" >"$TEST_TMP/README.md"
}

# run_readme_commands MODE: runs the script on the fixture. A stand-in `docker` comes
# first on PATH, so the tests behave the same where Docker is installed and where it is
# not (the toolbox image has none). The fixtures under $FAKE_DOCKER_DIR drive it. The
# timeout turns a hang (a block that was not detached) into a failure.
run_readme_commands() {
  local dir="$TEST_TMP/bin"
  mkdir -p "$dir" "$TEST_TMP/docker"
  if [[ ! -x "$dir/docker" ]]; then
    cat >"$dir/docker" <<'EOF'
#!/usr/bin/env bash
case "$*" in
  'compose ps -a --format json') cat "$FAKE_DOCKER_DIR/ps.json" ;;
  'compose config --services') cat "$FAKE_DOCKER_DIR/services" ;;
  'compose ps -a') echo "FAKE-COMPOSE-PS-TABLE" ;;
  *)
    echo "fake docker: unexpected arguments: $*" >&2
    exit 1
    ;;
esac
EOF
    chmod +x "$dir/docker"
  fi
  export FAKE_DOCKER_DIR="$TEST_TMP/docker"
  [[ -e "$FAKE_DOCKER_DIR/ps.json" ]] || : >"$FAKE_DOCKER_DIR/ps.json"
  [[ -e "$FAKE_DOCKER_DIR/services" ]] || : >"$FAKE_DOCKER_DIR/services"
  README_LOG_DIR="$TEST_TMP/logs" PATH="$dir:$PATH" \
    timeout 30 "$readme_commands" "$1" "$TEST_TMP/README.md"
}

# Covers: NFR-OPS-02
test_readme_commands_rejects_unknown_annotation() {
  new_temp_dir
  local annotation
  for annotation in \
    '<!-- ci: foreground -->' \
    '<!-- ci-skip -->' \
    '<!-- ci-skip: -->' \
    '<!-- ci-skip:  -->' \
    '<!-- ci-skp: network -->' \
    '<!-- ci: background --> and more' \
    '<!-- CI: background -->' \
    '<!-- ci: run-by-job -->' \
    '<!-- ci: run-by-job test lint -->' \
    '<!-- todo -->'; do
    rm -f "$TEST_TMP"/ran-*
    # The marker block comes first, so a script that ran blocks while it parsed would
    # leave the marker behind. The bad annotation is on line 7.
    write_readme <<EOF
# Setup

\`\`\`sh
touch @TMP@/ran-first
\`\`\`

$annotation
\`\`\`sh
touch @TMP@/ran-second
\`\`\`
EOF
    assert_status 1 run_readme_commands --run
    assert_contains "$OUTPUT" "README.md:7:" "no line number for: $annotation"
    assert_contains "$OUTPUT" "$annotation" "the annotation is not quoted for: $annotation"
    [[ ! -e "$TEST_TMP/ran-first" ]] || fail "a block ran before validation finished: $annotation"
    [[ ! -e "$TEST_TMP/ran-second" ]] || fail "the block ran: $annotation"
    assert_status 1 run_readme_commands --check
  done
}

# Covers: NFR-OPS-02
test_readme_commands_rejects_annotation_not_before_a_sh_block() {
  new_temp_dir
  local annotation
  for annotation in '<!-- ci: background -->' '<!-- ci-skip: needs a real key -->'; do
    # Prose between the annotation and the block, and a block in another language.
    write_readme <<EOF
$annotation
Run this first:

\`\`\`sh
touch @TMP@/ran-prose
\`\`\`

$annotation
\`\`\`bash
touch @TMP@/ran-bash
\`\`\`
EOF
    assert_status 1 run_readme_commands --run
    assert_contains "$OUTPUT" "README.md:1:" "the annotation before prose is not named"
    assert_contains "$OUTPUT" "README.md:8:" "the annotation before a bash block is not named"
    assert_contains "$OUTPUT" "not directly before a sh block"
    [[ ! -e "$TEST_TMP/ran-prose" ]] || fail "a block ran in a README with a stray annotation"
  done
}

# Covers: NFR-OPS-02
test_readme_commands_skips_only_allowed_blocks() {
  new_temp_dir
  local body i=0 blocks=""

  # A clone block is skipped. It would fail if it ran: the source does not exist.
  local clone_blocks=(
    "git clone $TEST_TMP/missing $TEST_TMP/dest
cd $TEST_TMP/dest"
    "git clone $TEST_TMP/missing && cd missing"
    "git clone \\
  $TEST_TMP/missing"
  )
  # A block whose every command needs a real key is skipped. A stand-in `make` first on
  # PATH leaves a marker when it runs, and the other commands leave their own (@N@
  # becomes the block's number), so a run shows; every command in these blocks needs the
  # key. The last one is the shape of the README's eval block.
  mkdir -p "$TEST_TMP/bin"
  printf '#!/usr/bin/env bash\ntouch %q\n' "$TEST_TMP/ran-make" >"$TEST_TMP/bin/make"
  chmod +x "$TEST_TMP/bin/make"
  local key_blocks=(
    'make eval YES=1'
    'make -s eval'
    'export ANTHROPIC_API_KEY=placeholder; make eval'
    'read -rs ANTHROPIC_API_KEY </dev/null && make eval YES=1'
    'LLM_PROVIDER=anthropic touch @TMP@/ran-@N@'
    'cp .env.example .env; make eval'
    'touch @TMP@/ran-@N@ .env'
    "sed -i 's/a/b/' .env || make eval"
    $'# phase 1, then phase 2\nmake eval SMS_PROMPT="current one-part" EVAL_MAX_USD=4 YES=1\nmake eval MODELS=claude-opus-5-5 EFFORTS="low high" CALLS=content YES=1'
  )
  for body in "${clone_blocks[@]}"; do
    blocks+=$'<!-- ci-skip: CI is already a checkout -->\n```sh\n'"$body"$'\n```\n\n'
  done
  for body in "${key_blocks[@]}"; do
    i=$((i + 1))
    blocks+=$'<!-- ci-skip: needs a real API key -->\n```sh\n'"${body//@N@/$i}"$'\n```\n\n'
  done
  blocks+=$'```sh\ntouch @TMP@/ran-ordinary\n```\n'
  printf '%s' "$blocks" | write_readme

  assert_status 0 run_readme_commands --run
  assert_contains "$OUTPUT" "skip (CI is already a checkout)"
  assert_contains "$OUTPUT" "skip (needs a real API key)"
  [[ -e "$TEST_TMP/ran-ordinary" ]] || fail "the unannotated block did not run"
  for ((i = 1; i <= ${#key_blocks[@]}; i++)); do
    [[ ! -e "$TEST_TMP/ran-$i" ]] || fail "a skipped block ran: ${key_blocks[$((i - 1))]}"
  done
  [[ ! -e "$TEST_TMP/ran-make" ]] || fail "a skipped block ran make"

  # A ci-skip on any other block is an error that names the block's line (6 here), and
  # nothing runs. `cat .env.example` only reads the example file, so it is not a key block.
  # shellcheck disable=SC2016 # the "$(" in the fixture must stay literal
  local rejected=(
    'make test'
    'docker compose up'
    'cat .env.example'
    'cd x'
    'git clone https://example.invalid/x.git && make test'
    'git clone https://example.invalid/x.git; rm -rf x'
    'git clone https://example.invalid/x.git | sh'
    'git clone $(make test)'
    'make evaluate'
    $'# set ANTHROPIC_API_KEY first\nmake test'
    # One ordinary command in a key block makes the whole block one CI must run, also
    # when it shares a line with a key command; a pipe or a substitution is not judged.
    $'make eval YES=1\nmake test'
    $'make test\nmake eval YES=1'
    $'export ANTHROPIC_API_KEY=placeholder\nrm -rf x'
    'make eval && make test'
    'make eval || touch x'
    'export ANTHROPIC_API_KEY=x; make test'
    'LLM_PROVIDER=anthropic make eval; rm -rf x'
    'make eval | tee log'
    'make eval YES=$(make test)'
  )
  for body in "${rejected[@]}"; do
    rm -f "$TEST_TMP"/ran-*
    write_readme <<EOF
\`\`\`sh
touch @TMP@/ran-first
\`\`\`

<!-- ci-skip: because I said so -->
\`\`\`sh
$body
\`\`\`
EOF
    assert_status 1 run_readme_commands --run
    assert_contains "$OUTPUT" "README.md:6:" "no line number for: $body"
    assert_contains "$OUTPUT" "ci-skip is allowed only" "no reason given for: $body"
    [[ ! -e "$TEST_TMP/ran-first" ]] || fail "a block ran although ci-skip on '$body' is invalid"
  done
}

# Covers: NFR-OPS-02
test_readme_commands_runs_blocks_in_order_and_stops_at_the_first_failure() {
  new_temp_dir
  write_readme <<'EOF'
```sh
cd /
echo one >>@TMP@/order
```

```sh
pwd >@TMP@/cwd
echo two >>@TMP@/order
```

```sh
echo three >>@TMP@/order
false
echo not-reached >>@TMP@/order
```

```sh
echo four >>@TMP@/order
```
EOF
  assert_status 1 run_readme_commands --run
  assert_contains "$OUTPUT" "README.md:11:" "the failing block is not named"
  assert_contains "$OUTPUT" "exit code 1"
  assert_eq $'one\ntwo\nthree' "$(<"$TEST_TMP/order")" "blocks ran out of order or past the failure"
  # Every block starts in the README's directory; a `cd` in one block does not leak.
  assert_eq "$(cd "$TEST_TMP" && pwd)" "$(<"$TEST_TMP/cwd")" "blocks do not run from the README directory"

  write_readme <<'EOF'
```sh
exit 3
```
EOF
  assert_status 1 run_readme_commands --run
  assert_contains "$OUTPUT" "exit code 3"
}

# Covers: NFR-OPS-02
test_readme_commands_ignores_blocks_that_are_not_sh() {
  new_temp_dir
  # Only the last block is a `sh` block: the others use another language, carry more in
  # the info string, or sit inside a longer or a tilde fence.
  write_readme <<'EOF'
```text
touch @TMP@/ran-text
```

```bash
touch @TMP@/ran-bash
```

```yaml
run: touch @TMP@/ran-yaml
```

```sh title="x"
touch @TMP@/ran-info
```

````markdown
```sh
touch @TMP@/ran-nested
```
````

~~~sh
touch @TMP@/ran-tilde
~~~

```sh
touch @TMP@/ran-sh
```
EOF
  assert_status 0 run_readme_commands --check
  assert_contains "$OUTPUT" "README.md:27: run: touch"
  assert_eq "1" "$(printf '%s\n' "$OUTPUT" | grep -c ': run: ')" "the plan lists more than one block"
  assert_status 0 run_readme_commands --run
  [[ -e "$TEST_TMP/ran-sh" ]] || fail "the sh block did not run"
  local marker
  for marker in text bash yaml info nested tilde; do
    [[ ! -e "$TEST_TMP/ran-$marker" ]] || fail "a $marker block ran"
  done
}

# Covers: NFR-OPS-02
test_readme_commands_check_prints_the_plan_and_runs_nothing() {
  new_temp_dir
  write_readme <<'EOF'
# Setup

<!-- ci-skip: CI is already a checkout -->
```sh
git clone https://example.invalid/x.git
```

```sh
touch @TMP@/ran-ordinary
```

<!-- ci: background -->
```sh
touch @TMP@/ran-background
```
EOF
  assert_status 0 run_readme_commands --check
  assert_contains "$OUTPUT" "README.md:4: skip (CI is already a checkout): git clone https://example.invalid/x.git"
  assert_contains "$OUTPUT" "README.md:8: run: touch"
  assert_contains "$OUTPUT" "README.md:13: background: touch"
  [[ ! -e "$TEST_TMP/ran-ordinary" && ! -e "$TEST_TMP/ran-background" ]] ||
    fail "--check ran a block"
}

# Covers: NFR-OPS-02
test_readme_commands_runs_a_background_block_detached_and_calls_the_wait_command() {
  new_temp_dir
  # The block starts, then waits for a release file that only the test creates, after the
  # script has returned. A block that were not detached would stop the script from ever
  # reaching the wait command, and one that kept the script's stdout open would stop the
  # capture below from returning before the block ends.
  write_readme <<'EOF'
<!-- ci: background -->
```sh
set -e
echo from-background
touch @TMP@/started
for i in $(seq 1 600); do [ -e @TMP@/release ] && break; sleep 0.1; done
touch @TMP@/finished
```

```sh
test -e @TMP@/started
touch @TMP@/after-background
```
EOF
  export README_WAIT_CMD="for i in \$(seq 1 600); do [ -e '$TEST_TMP/started' ] && break; sleep 0.1; done; [ -e '$TEST_TMP/started' ] || exit 1; echo called >>'$TEST_TMP/wait-calls'"
  assert_status 0 run_readme_commands --run
  assert_eq "called" "$(<"$TEST_TMP/wait-calls")" "the wait command was not called exactly once"
  [[ -e "$TEST_TMP/after-background" ]] || fail "the block after the background block did not run"
  [[ ! -e "$TEST_TMP/finished" ]] || fail "the script returned only after the background block ended"
  assert_not_contains "$OUTPUT" "from-background" "the block's output went to the script's output"
  assert_contains "$(<"$TEST_TMP/logs/block-2.log")" "from-background" "the block's output is not in its log"

  touch "$TEST_TMP/release"
  local i
  for ((i = 0; i < 50; i++)); do
    [[ -e "$TEST_TMP/finished" ]] && break
    sleep 0.1
  done
  [[ -e "$TEST_TMP/finished" ]] || fail "the background block did not keep running after the script exited"
}

# Covers: NFR-OPS-02
test_readme_commands_fails_when_the_wait_command_fails() {
  new_temp_dir
  write_readme <<'EOF'
<!-- ci: background -->
```sh
set -e
echo background-says-hello
touch @TMP@/said
```

```sh
touch @TMP@/ran-after
```
EOF
  # The wait command fails only once the block has written its log line, so the log
  # tail is complete when the script reads it.
  export README_WAIT_CMD="for i in \$(seq 1 100); do [ -e '$TEST_TMP/said' ] && break; sleep 0.1; done; [ -e '$TEST_TMP/said' ] && exit 1; exit 2"
  assert_status 1 run_readme_commands --run
  assert_contains "$OUTPUT" "README.md:2: background block: the wait command exited with code 1"
  assert_contains "$OUTPUT" "FAKE-COMPOSE-PS-TABLE" "the compose table is not printed"
  assert_contains "$OUTPUT" "background-says-hello" "the log tail is not printed"
  [[ ! -e "$TEST_TMP/ran-after" ]] || fail "a block ran after the failed wait"
}

# Covers: NFR-OPS-02
test_readme_commands_fails_on_an_unterminated_fence() {
  new_temp_dir
  local fence
  for fence in '```sh' '```text'; do
    rm -f "$TEST_TMP"/ran-*
    write_readme <<EOF
\`\`\`sh
touch @TMP@/ran-first
\`\`\`

$fence
touch @TMP@/ran-second
EOF
    assert_status 1 run_readme_commands --run
    assert_contains "$OUTPUT" "README.md:5: unterminated code fence"
    [[ ! -e "$TEST_TMP/ran-first" ]] || fail "a block ran in a README with an unterminated fence"
  done
}

# Covers: NFR-OPS-02
test_readme_commands_rejects_bad_usage_with_exit_2() {
  new_temp_dir
  write_readme <<'EOF'
```sh
true
```
EOF
  assert_status 2 "$readme_commands"
  assert_contains "$OUTPUT" "Usage:"
  assert_status 2 "$readme_commands" --bogus "$TEST_TMP/README.md"
  assert_contains "$OUTPUT" "Usage:"
  assert_status 2 "$readme_commands" --check --run "$TEST_TMP/README.md"
  assert_status 2 "$readme_commands" --check "$TEST_TMP/README.md" "$TEST_TMP/README.md"
  assert_status 2 "$readme_commands" --check "$TEST_TMP/missing.md"
  assert_contains "$OUTPUT" "cannot read"
  assert_status 0 "$readme_commands" --check "$TEST_TMP/README.md"
}

# write_background_readme: a README whose only block is a background `true`.
write_background_readme() {
  write_readme <<'EOF'
<!-- ci: background -->
```sh
true
```
EOF
}

# Covers: NFR-OPS-02
test_readme_commands_default_wait_reads_both_compose_json_formats() {
  new_temp_dir
  write_background_readme
  mkdir -p "$TEST_TMP/docker"
  printf '%s\n' db api seed >"$TEST_TMP/docker/services"
  local format
  for format in lines array; do
    if [[ "$format" == lines ]]; then
      cat >"$TEST_TMP/docker/ps.json" <<'EOF'
{"Service":"db","State":"running","Health":"healthy","ExitCode":0}
{"Service":"api","State":"running","Health":"","ExitCode":0}
{"Service":"seed","State":"exited","Health":"","ExitCode":0}
EOF
    else
      cat >"$TEST_TMP/docker/ps.json" <<'EOF'
[{"Service":"db","State":"running","Health":"healthy","ExitCode":0},
 {"Service":"api","State":"running","Health":"","ExitCode":0},
 {"Service":"seed","State":"exited","Health":"","ExitCode":0}]
EOF
    fi
    assert_status 0 run_readme_commands --run
    assert_contains "$OUTPUT" "every service is up" "compose ps output in the $format format"
  done
}

# Covers: NFR-OPS-02
test_readme_commands_default_wait_fails_at_once_on_an_unhealthy_or_failed_service() {
  new_temp_dir
  write_background_readme
  mkdir -p "$TEST_TMP/docker"
  printf '%s\n' db api >"$TEST_TMP/docker/services"
  export README_WAIT_TIMEOUT=30
  export README_WAIT_INTERVAL=0.2

  # The api is still starting, so the verdict is "pending", but the db is unhealthy.
  cat >"$TEST_TMP/docker/ps.json" <<'EOF'
{"Service":"api","State":"running","Health":"starting","ExitCode":0}
{"Service":"db","State":"running","Health":"unhealthy","ExitCode":0}
EOF
  assert_status 1 run_readme_commands --run
  assert_contains "$OUTPUT" "service db is unhealthy"
  assert_not_contains "$OUTPUT" "timed out"

  cat >"$TEST_TMP/docker/ps.json" <<'EOF'
{"Service":"db","State":"running","Health":"healthy","ExitCode":0}
{"Service":"api","State":"exited","Health":"","ExitCode":3}
EOF
  assert_status 1 run_readme_commands --run
  assert_contains "$OUTPUT" "service api exited with code 3"
  assert_not_contains "$OUTPUT" "timed out"
}

# Covers: NFR-OPS-02
test_readme_commands_default_wait_times_out_while_a_service_has_no_container() {
  new_temp_dir
  write_background_readme
  mkdir -p "$TEST_TMP/docker"
  printf '%s\n' db api >"$TEST_TMP/docker/services"
  # The db is healthy, the api container is not created yet: that is not "all healthy".
  cat >"$TEST_TMP/docker/ps.json" <<'EOF'
{"Service":"db","State":"running","Health":"healthy","ExitCode":0}
EOF
  export README_WAIT_TIMEOUT=1
  export README_WAIT_INTERVAL=0.2
  assert_status 1 run_readme_commands --run
  assert_contains "$OUTPUT" "timed out after 1s"
  assert_contains "$OUTPUT" "api (no container yet)"
  assert_contains "$OUTPUT" "FAKE-COMPOSE-PS-TABLE"
}

# Covers: NFR-OPS-02
test_readme_commands_default_wait_fails_when_the_background_block_dies() {
  new_temp_dir
  write_readme <<'EOF'
<!-- ci: background -->
```sh
echo boom-from-the-block
exit 4
```
EOF
  export README_WAIT_TIMEOUT=30
  export README_WAIT_INTERVAL=0.2
  assert_status 1 run_readme_commands --run
  assert_contains "$OUTPUT" "the block exited with code 4 before the services were up"
  assert_contains "$OUTPUT" "boom-from-the-block" "the log tail is not printed"
  assert_not_contains "$OUTPUT" "timed out"
}

# write_workflow: stores stdin as the fixture's .github/workflows/ci.yml, next to the
# fixture README, where readme-commands looks for it.
write_workflow() {
  mkdir -p "$TEST_TMP/.github/workflows"
  cat >"$TEST_TMP/.github/workflows/ci.yml"
}

# fake_make: a stand-in `make` first on PATH, which leaves $TEST_TMP/ran-make behind, so
# a run-by-job block that readme-commands ran by mistake shows.
fake_make() {
  mkdir -p "$TEST_TMP/bin"
  cat >"$TEST_TMP/bin/make" <<'EOF'
#!/usr/bin/env bash
touch "$FAKE_MAKE_MARKER"
EOF
  chmod +x "$TEST_TMP/bin/make"
  export FAKE_MAKE_MARKER="$TEST_TMP/ran-make"
}

# A workflow shaped like ours: the test job runs `make test` as a single-line step with
# an env, and the lint job runs two targets. Every other job holds `make test` only in a
# form that may not run, or not as written: a `run: |` block, a guarded step or job, a
# step that may fail, another working directory, a nested key, or a comment.
write_fixture_workflow() {
  write_workflow <<'EOF'
name: CI
on:
  pull_request:
jobs:
  lint:
    runs-on: ubuntu-24.04
    steps:
      - name: Lint and typecheck
        run: make lint typecheck
  test:
    runs-on: ubuntu-24.04
    steps:
      - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1
      - name: Tests in containers
        env:
          COMPOSE_FILE: compose.yaml:compose.ci.yaml
        run: make test
  multi:
    runs-on: ubuntu-24.04
    steps:
      - run: |
          make test
  guarded:
    runs-on: ubuntu-24.04
    steps:
      - name: Only on push
        if: github.event_name == 'push'
        run: make test
  optional:
    runs-on: ubuntu-24.04
    steps:
      - run: make test
        continue-on-error: true
  skipped:
    if: false
    runs-on: ubuntu-24.04
    steps:
      - run: make test
  elsewhere:
    runs-on: ubuntu-24.04
    steps:
      - run: make test
        working-directory: web
  nested:
    runs-on: ubuntu-24.04
    steps:
      - uses: some/action@3d3c42e5aac5ba805825da76410c181273ba90b1
        with:
          run: make test
  commented:
    runs-on: ubuntu-24.04
    steps:
      - name: Disabled
#        run: make test
        run: echo off
EOF
}

# Covers: NFR-OPS-02
test_readme_commands_leaves_a_run_by_job_block_to_the_job_that_runs_it() {
  new_temp_dir
  fake_make
  write_fixture_workflow
  write_readme <<'EOF'
# Tests

<!-- ci: run-by-job test -->
```sh
make test
```

```sh
touch @TMP@/ran-after
```
EOF
  assert_status 0 run_readme_commands --check
  assert_contains "$OUTPUT" "README.md:4: run by CI job test: make test"
  assert_status 0 run_readme_commands --run
  assert_contains "$OUTPUT" "run by CI job test: make test"
  assert_contains "$OUTPUT" "1 blocks ran, 0 background, 0 skipped, 1 run by another CI job"
  [[ ! -e "$TEST_TMP/ran-make" ]] || fail "readme-commands ran the block that the test job runs"
  [[ -e "$TEST_TMP/ran-after" ]] || fail "the block after the run-by-job block did not run"
}

# Covers: NFR-OPS-02
test_readme_commands_rejects_run_by_job_unless_that_job_runs_the_same_make_command() {
  new_temp_dir
  fake_make
  write_fixture_workflow
  local i jobs bodies expects
  jobs=(deploy test lint multi guarded optional skipped elsewhere nested commented test test test)
  bodies=(
    'make test'
    'make lint'
    'make lint'
    'make test'
    'make test'
    'make test'
    'make test'
    'make test'
    'make test'
    'make test'
    $'make test\nmake lint'
    './scripts/test/run.sh'
    'make test && echo done'
  )
  expects=(
    'has no job "deploy"'
    'job "test" in .github/workflows/ci.yml has no step "run: make lint"'
    'job "lint" in .github/workflows/ci.yml has no step "run: make lint"'
    'job "multi" in .github/workflows/ci.yml has no step "run: make test"'
    'job "guarded" in .github/workflows/ci.yml has no step "run: make test"'
    'job "optional" in .github/workflows/ci.yml has no step "run: make test"'
    'job "skipped" in .github/workflows/ci.yml has no step "run: make test"'
    'job "elsewhere" in .github/workflows/ci.yml has no step "run: make test"'
    'job "nested" in .github/workflows/ci.yml has no step "run: make test"'
    'job "commented" in .github/workflows/ci.yml has no step "run: make test"'
    'allowed only for a block that is a single make command'
    'allowed only for a block that is a single make command'
    'allowed only for a block that is a single make command'
  )
  for i in "${!jobs[@]}"; do
    rm -f "$TEST_TMP"/ran-*
    # A marker block first: validation must fail before anything runs.
    # shellcheck disable=SC2016 # the backticks are Markdown fences, not expansions
    printf '```sh\ntouch @TMP@/ran-first\n```\n\n<!-- ci: run-by-job %s -->\n```sh\n%s\n```\n' \
      "${jobs[$i]}" "${bodies[$i]}" | write_readme
    assert_status 1 run_readme_commands --run
    assert_contains "$OUTPUT" "README.md:6:" "no line number for case $i"
    assert_contains "$OUTPUT" "${expects[$i]}" "wrong error for case $i"
    [[ ! -e "$TEST_TMP/ran-first" ]] || fail "a block ran before validation failed (case $i)"
    [[ ! -e "$TEST_TMP/ran-make" ]] || fail "the run-by-job block ran (case $i)"
    assert_status 1 run_readme_commands --check
  done

  # Without a workflow file there is no job to hand the block to.
  rm -rf "$TEST_TMP/.github"
  # shellcheck disable=SC2016 # the backticks are Markdown fences, not expansions
  printf '<!-- ci: run-by-job test -->\n```sh\nmake test\n```\n' | write_readme
  assert_status 1 run_readme_commands --check
  assert_contains "$OUTPUT" "there is no workflow at .github/workflows/ci.yml"
}

# Covers: NFR-OPS-02
test_readme_commands_accepts_this_repos_readme() {
  # The real README against the real workflow: every annotation is valid, and the block
  # handed to the test job is one that the test job really runs.
  assert_status 0 "$readme_commands" --check "$REPO_ROOT/README.md"
  assert_contains "$OUTPUT" "run by CI job test: make test"
}
