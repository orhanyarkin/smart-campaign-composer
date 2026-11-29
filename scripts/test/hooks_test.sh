# Tests for the Claude Code hooks in .claude/hooks/ and their wiring.
# shellcheck shell=bash

block_hook="$REPO_ROOT/.claude/hooks/block-env-bash.sh"
format_hook="$REPO_ROOT/.claude/hooks/format.sh"

# bash_input prints the PreToolUse input for a Bash command.
bash_input() {
  jq -n --arg c "$1" '{tool_name: "Bash", tool_input: {command: $c}}'
}

# edit_input prints the PostToolUse input for an edited file.
edit_input() {
  jq -n --arg f "$1" '{tool_name: "Edit", tool_input: {file_path: $f}}'
}

# run_block_hook runs the Bash hook on a command. Exit code in $CODE, stderr in $OUTPUT.
run_block_hook() {
  CODE=0
  OUTPUT="$(bash_input "$1" | "$block_hook" 2>&1)" || CODE=$?
}

assert_blocked() {
  local c
  for c in "$@"; do
    run_block_hook "$c"
    assert_eq 2 "$CODE" "expected the hook to block: $c"
    assert_contains "$OUTPUT" "Blocked by .claude/hooks/block-env-bash.sh"
  done
}

assert_allowed() {
  local c
  for c in "$@"; do
    run_block_hook "$c"
    assert_eq 0 "$CODE" "expected the hook to allow: $c (output: $OUTPUT)"
  done
}

# path_without dir tool... fills dir with links to every tool on PATH that the
# hooks may need, except the named ones.
path_without() {
  local dir="$1" tool
  shift
  mkdir -p "$dir"
  for tool in bash env cat dirname gofmt jq; do
    if [[ " $* " == *" $tool "* ]]; then
      continue
    fi
    if command -v "$tool" >/dev/null 2>&1; then
      ln -sf "$(command -v "$tool")" "$dir/$tool"
    fi
  done
}

# Covers: TOOL-02
test_hook_blocks_cat_env() {
  # The commands are data for the hook, so $HOME stays unexpanded on purpose.
  # shellcheck disable=SC2016
  assert_blocked 'cat .env' 'cat ./.env' 'head -n 3 .env.local' 'grep KEY .env' \
    'cp .env /tmp/backup' 'less "$HOME/project/.env.production"' 'ls -la .env*' \
    'cat .env.example .env' 'cp .env.example .env' 'wc -l<.env'
  assert_contains "$OUTPUT" ".env.example is allowed"
}

# Covers: TOOL-02
test_hook_blocks_source_env() {
  assert_blocked 'source .env' '. ./.env' 'set -a; . .env; set +a' 'source .env.local && make up'
}

# Covers: TOOL-02
test_hook_blocks_docker_compose_config() {
  assert_blocked 'docker compose config' 'docker compose --profile test config' \
    'docker-compose config --services' 'cd x && docker compose -f compose.yaml config'
  assert_contains "$OUTPUT" "docker compose config"
}

# Covers: TOOL-02
test_hook_blocks_commands_that_print_container_environment() {
  assert_blocked 'docker inspect scc-api-1' 'docker container inspect scc-api-1' \
    "docker inspect --format '{{.Config.Env}}' scc-api-1" \
    'docker exec scc-api-1 env' 'docker compose exec api printenv' \
    'docker compose --profile test run --rm tools env' 'docker exec -it x /usr/bin/env' \
    'docker compose exec api cat /proc/1/environ' 'docker exec scc-db-1 env|grep POSTGRES' \
    'docker compose exec db printenv;' 'docker exec x env>out' 'docker compose exec db sh -c "env"' \
    "docker compose exec db sh -c 'printenv'" 'docker exec x cat /proc/self/environ' \
    'docker exec x cat /proc/1/task/1/environ'
  assert_contains "$OUTPUT" "environment"
  # Commands that only look like it stay allowed.
  assert_allowed 'docker compose ps' 'docker image inspect scc-backend:local' \
    'docker compose run --rm tools go test ./...' 'docker compose exec db psql -c "select 1"' \
    'docker compose run --rm tools scripts/test/run.sh' 'grep -rn environment docs/' 'make test' \
    'cat docs/environment.md' 'gh api repos/o/r/environments' 'docker compose exec db envsubst'
}

# Covers: TOOL-02
test_hook_blocks_text_that_only_mentions_env() {
  # In doubt it blocks (D-16): the hook does not parse which text is data. A commit
  # message or heredoc that only names .env is blocked too; the message goes in a file
  # (`git commit -F <file>`) and file contents are written with the Write tool.
  assert_blocked 'git commit -m "Block reads of .env"' \
    $'git commit -F - <<\'EOF\'\nNever cat .env\nEOF' \
    $'cat > notes.txt <<\'EOF\'\nsource .env\nEOF' "grep -rn '.env' docs/"
  assert_allowed 'git commit -F /tmp/scratch/commit-msg.txt'
}

# Covers: TOOL-02
test_hook_allows_env_example() {
  assert_allowed 'cat .env.example' 'git diff -- .env.example' \
    'grep -c = .env.example' 'git add .env.example Makefile'
}

# Covers: TOOL-02
test_hook_allows_unrelated_command() {
  assert_allowed 'ls -la' 'make test' 'git status --short' 'docker compose up -d --wait' \
    'node -e "console.log(process.env.HOME)"' 'cat .envrc.md' 'grep -r environment docs/'
}

# Covers: TOOL-02
test_hook_fails_closed_without_jq() {
  new_temp_dir
  local code=0 out
  path_without "$TEST_TMP/bin" jq
  # The input is built before PATH is narrowed, then piped in by bash itself.
  local input
  input="$(bash_input 'ls -la')"
  out="$(PATH="$TEST_TMP/bin" bash "$block_hook" <<<"$input" 2>&1)" || code=$?
  assert_eq 2 "$code" "the hook must block when jq is missing"
  assert_contains "$out" "jq is needed"
}

# Covers: TOOL-03
test_format_hook_formats_go_file() {
  new_temp_dir
  local file="$TEST_TMP/main.go" code=0 out
  printf 'package main\nfunc  main( ) {\nx:=1\n_ = x\n}\n' >"$file"
  out="$(edit_input "$file" | "$format_hook" 2>&1)" || code=$?
  assert_eq 0 "$code" "the hook failed: $out"
  assert_eq "" "$(gofmt -l "$file")" "the file is not gofmt'ed after the hook"
}

# Covers: TOOL-03
test_format_hook_runs_pinned_prettier_on_ts_and_vue() {
  new_temp_dir
  # A stub stands in for web/node_modules/.bin/prettier and records its arguments.
  mkdir -p "$TEST_TMP/web/node_modules/.bin"
  # shellcheck disable=SC2016 # the stub expands $* when it runs
  printf '#!/usr/bin/env bash\nprintf "%%s\\n" "$*" >>"%s/prettier-calls"\n' "$TEST_TMP" \
    >"$TEST_TMP/web/node_modules/.bin/prettier"
  chmod +x "$TEST_TMP/web/node_modules/.bin/prettier"
  local file code out
  for file in "$TEST_TMP/app.ts" "$TEST_TMP/App.vue"; do
    printf 'x\n' >"$file"
    code=0
    out="$(edit_input "$file" | CLAUDE_PROJECT_DIR="$TEST_TMP" "$format_hook" 2>&1)" || code=$?
    assert_eq 0 "$code" "the hook failed on $file: $out"
  done
  assert_eq "--log-level warn --write $TEST_TMP/app.ts
--log-level warn --write $TEST_TMP/App.vue" "$(<"$TEST_TMP/prettier-calls")" \
    "the hook must run the project's prettier with --write on each edited file"
}

# Covers: TOOL-03
test_format_hook_ignores_other_files() {
  new_temp_dir
  local file before code=0
  for file in "$TEST_TMP/notes.md" "$TEST_TMP/data.json" "$TEST_TMP/run.sh"; do
    printf 'a   messy\tfile  {"x":1}\n\n\n' >"$file"
    before="$(sha256sum "$file")"
    edit_input "$file" | CLAUDE_PROJECT_DIR="$TEST_TMP" "$format_hook" || code=$?
    assert_eq 0 "$code" "the hook must succeed on $file"
    assert_eq "$before" "$(sha256sum "$file")" "the hook changed $file"
  done
}

# Covers: TOOL-03
test_format_hook_reports_missing_tool() {
  new_temp_dir
  local code out input

  # No web/node_modules under the project dir: prettier is missing.
  printf 'const a = 1\n' >"$TEST_TMP/app.ts"
  printf '<template><p>x</p></template>\n' >"$TEST_TMP/App.vue"
  for file in "$TEST_TMP/app.ts" "$TEST_TMP/App.vue"; do
    code=0
    out="$(edit_input "$file" | CLAUDE_PROJECT_DIR="$TEST_TMP" "$format_hook" 2>&1)" || code=$?
    assert_eq 2 "$code" "a missing prettier must fail the hook"
    assert_contains "$out" "prettier was not found"
    assert_contains "$out" "npm ci"
  done

  # gofmt missing.
  printf 'package main\n' >"$TEST_TMP/main.go"
  path_without "$TEST_TMP/no-gofmt" gofmt
  input="$(edit_input "$TEST_TMP/main.go")"
  code=0
  out="$(PATH="$TEST_TMP/no-gofmt" bash "$format_hook" <<<"$input" 2>&1)" || code=$?
  assert_eq 2 "$code" "a missing gofmt must fail the hook"
  assert_contains "$out" "gofmt was not found"

  # jq missing.
  path_without "$TEST_TMP/no-jq" jq
  code=0
  out="$(PATH="$TEST_TMP/no-jq" bash "$format_hook" <<<"$input" 2>&1)" || code=$?
  assert_eq 2 "$code" "a missing jq must fail the hook"
  assert_contains "$out" "jq is needed"
}

# Covers: TOOL-02, TOOL-03
test_claude_settings_wires_both_hooks() {
  local settings="$REPO_ROOT/.claude/settings.json"
  jq -e '.hooks.PreToolUse[] | select(.matcher == "Bash") | .hooks[]
    | select(.command | endswith("/.claude/hooks/block-env-bash.sh"))' "$settings" >/dev/null ||
    fail "settings.json does not run block-env-bash.sh before Bash"
  jq -e '.hooks.PostToolUse[] | select(.matcher == "Edit|Write") | .hooks[]
    | select(.command | endswith("/.claude/hooks/format.sh"))' "$settings" >/dev/null ||
    fail "settings.json does not run format.sh after Edit and Write"
  [[ -x "$block_hook" && -x "$format_hook" ]] || fail "the hooks must be executable"
}

push_hook="$REPO_ROOT/.claude/hooks/block-push-main.sh"

# git_repo DIR BRANCH: a fresh repository in DIR with one commit, on BRANCH.
git_repo() {
  git init -q -b "$2" "$1"
  git -C "$1" -c user.name=hook-test -c user.email=hook-test -c commit.gpgsign=false \
    commit -q --allow-empty -m init
}

# run_push_hook DIR COMMAND: runs the push hook as Claude Code would, with DIR as the
# command's working directory. Exit code in $CODE, stderr in $OUTPUT.
run_push_hook() {
  CODE=0
  OUTPUT="$(jq -n --arg c "$2" --arg d "$1" '{tool_name: "Bash", tool_input: {command: $c}, cwd: $d}' |
    "$push_hook" 2>&1)" || CODE=$?
}

assert_push_blocked() { # DIR COMMAND...
  local dir="$1" c
  shift
  for c in "$@"; do
    run_push_hook "$dir" "$c"
    assert_eq 2 "$CODE" "expected the push hook to block: $c"
    assert_contains "$OUTPUT" "Blocked by .claude/hooks/block-push-main.sh"
  done
}

assert_push_allowed() { # DIR COMMAND...
  local dir="$1" c
  shift
  for c in "$@"; do
    run_push_hook "$dir" "$c"
    assert_eq 0 "$CODE" "expected the push hook to allow: $c (output: $OUTPUT)"
  done
}

# Covers: TOOL-10
test_push_hook_blocks_push_on_main() {
  new_temp_dir
  git_repo "$TEST_TMP/repo" main
  assert_push_blocked "$TEST_TMP/repo" 'git push' 'git push -u origin HEAD' 'git push origin' \
    'git --no-pager push' 'git -C . push' 'make verify && git push' 'git push --dry-run'
  assert_contains "$OUTPUT" "the current branch is main"

  # A detached HEAD has no branch to judge, so its push is blocked too.
  git -C "$TEST_TMP/repo" checkout -q --detach
  assert_push_blocked "$TEST_TMP/repo" 'git push origin HEAD:refs/heads/feature'
  assert_contains "$OUTPUT" "detached HEAD"
}

# Covers: TOOL-10
test_push_hook_blocks_a_push_that_names_main_from_any_branch() {
  new_temp_dir
  git_repo "$TEST_TMP/repo" s1-audience
  # The plain targets, a second push in the same command, and main in quotes, brackets
  # or before a redirection.
  assert_push_blocked "$TEST_TMP/repo" 'git push origin main' 'git push -u origin main' \
    'git push origin HEAD:main' 'git push origin s1-audience:main' \
    'git push origin s1-audience:refs/heads/main' 'git push origin main --dry-run' \
    'git push -u origin s1-audience && git push origin s1-audience:main' \
    'git push origin s1-audience; git push -u origin main' \
    'git push origin "HEAD:main"' "git push origin 'main'" '(git push origin main)' \
    'git push origin main>push.log'
  assert_contains "$OUTPUT" "the command pushes and names main"
  # In doubt it blocks (D-16): main named anywhere in a command that pushes, even where
  # it is harmless. These are the accepted false alarms; push in a command of its own.
  assert_push_blocked "$TEST_TMP/repo" 'git push origin s1-audience && git log --oneline main' \
    $'git push -u origin s1-audience\ngh pr create --base main --body-file pr.md'
}

# Covers: TOOL-10
test_push_hook_blocks_a_push_combined_with_a_branch_switch() {
  new_temp_dir
  git_repo "$TEST_TMP/repo" s1-audience
  # The branch read before the command runs is not the one the push starts from.
  assert_push_blocked "$TEST_TMP/repo" \
    'git switch main && git merge --ff-only s1-audience && git push' \
    'git checkout main && git push' 'git -C . switch other; git push' \
    'git checkout -q @{-1} && git push'
  assert_contains "$OUTPUT" "also switches branch"
}

# Covers: TOOL-10
test_push_hook_blocks_pushes_of_every_branch() {
  new_temp_dir
  git_repo "$TEST_TMP/repo" s1-audience
  assert_push_blocked "$TEST_TMP/repo" 'git push --all origin' 'git push --mirror' \
    'git push --all=origin' "git push origin 'refs/heads/*:refs/heads/*'"
  assert_contains "$OUTPUT" "every branch"
}

# Covers: TOOL-10
test_push_hook_allows_push_on_a_feature_branch() {
  new_temp_dir
  git_repo "$TEST_TMP/repo" ci-speed
  assert_push_allowed "$TEST_TMP/repo" 'git push' 'git push -u origin ci-speed' \
    'git push origin HEAD' 'git push origin maintenance' 'git push origin feature/main' \
    'git push -u origin main-fix' 'git push -q 2>&1 | tail -2' 'git --no-pager push origin ci-speed'
}

# Covers: TOOL-10
test_push_hook_ignores_commands_without_git_push() {
  new_temp_dir
  git_repo "$TEST_TMP/repo" main
  assert_push_allowed "$TEST_TMP/repo" 'git status' 'git log --grep push main' \
    'git commit -F msg.txt' 'gh pr create --draft --body-file pr.md' 'make test' \
    'git pull --ff-only' 'git switch -c s1-audience' 'git stash push -m wip' \
    'git config push.default' 'git switch main && git pull --ff-only' 'ls *.go'
  # Outside a repository a push fails by itself, and there is no branch to judge.
  assert_push_allowed "$TEST_TMP" 'git push'
}

# Covers: TOOL-10
test_push_hook_fails_closed_without_jq() {
  new_temp_dir
  local code=0 out input
  path_without "$TEST_TMP/bin" jq
  input="$(jq -n '{tool_name: "Bash", tool_input: {command: "ls"}, cwd: "/"}')"
  out="$(PATH="$TEST_TMP/bin" bash "$push_hook" <<<"$input" 2>&1)" || code=$?
  assert_eq 2 "$code" "the push hook must block when jq is missing"
  assert_contains "$out" "jq is needed"
}

# Covers: TOOL-10
test_claude_settings_wires_the_push_hook() {
  local settings="$REPO_ROOT/.claude/settings.json"
  jq -e '.hooks.PreToolUse[] | select(.matcher == "Bash") | .hooks[]
    | select(.command | endswith("/.claude/hooks/block-push-main.sh"))' "$settings" >/dev/null ||
    fail "settings.json does not run block-push-main.sh before Bash"
  [[ -x "$push_hook" ]] || fail "block-push-main.sh must be executable"
}
