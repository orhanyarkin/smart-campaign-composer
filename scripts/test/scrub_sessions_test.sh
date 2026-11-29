# Tests for scripts/scrub-sessions and scripts/scrub-allowlist.txt (DEL-06).
# shellcheck shell=bash

scrub="$REPO_ROOT/scripts/scrub-sessions"

# Fake secrets are assembled at run time, so no token-shaped string sits in this file:
# the CI secret scan covers the whole tree.
repeat_char() { # char count
  printf '%*s' "$2" '' | tr ' ' "$1"
}
anthropic_key() { printf 'sk-ant-%s' "api03-$(repeat_char k 40)"; }
github_classic_token() { printf 'gh%s_%s' p "$(repeat_char a 36)"; }
github_fine_grained_token() { printf 'github_pat_%s' "$(repeat_char b 30)"; }
aws_access_key() { printf 'AKIA%s' "$(repeat_char Q 16)"; }
slack_token() { printf 'xox%s-%s' b "$(repeat_char 1 12)"; }
bearer_body() { repeat_char c 32; }
# A private key block of four lines: header, two body lines, footer.
pem_block() {
  printf '%s%s\n' '-----BEGIN ' 'RSA PRIVATE KEY-----'
  repeat_char M 64
  echo
  repeat_char N 64
  echo
  printf '%s%s\n' '-----END ' 'RSA PRIVATE KEY-----'
}

# run_in runs a command from another working directory.
run_in() { # dir command...
  local dir="$1"
  shift
  (cd "$dir" && "$@")
}

# assert_same_file fails unless both files hold the same bytes.
assert_same_file() { # expected_file actual_file [message]
  cmp -s "$1" "$2" || fail "${3:-files differ}" "expected: $(<"$1")" "actual:   $(<"$2")"
}

# Covers: DEL-06
test_scrub_masks_email_addresses() {
  new_temp_dir
  local f="$TEST_TMP/emails.txt"
  {
    printf '%s\n' 'plain: jane.doe@example.com'
    printf '%s\n' 'subdomain: ops@mail.eu.example.org'
    printf '%s\n' 'tagged: jane+campaigns@example.co.uk'
    printf '%s\n' 'uppercase, then a full stop: JANE@EXAMPLE.COM.'
    printf '%s\n' 'regex-escaped dot: sed -e s/jane@example\.com/x/g notes.txt'
    printf '%s\n' 'in a query string: https://example.com/?to=jane@example.com&x=1'
    printf '%s\n' 'two on a line: a@b.example.com, c@d.example.net'
  } >"$f"
  {
    printf '%s\n' 'plain: <redacted-email>'
    printf '%s\n' 'subdomain: <redacted-email>'
    printf '%s\n' 'tagged: <redacted-email>'
    printf '%s\n' 'uppercase, then a full stop: <redacted-email>.'
    printf '%s\n' 'regex-escaped dot: sed -e s/<redacted-email>/x/g notes.txt'
    printf '%s\n' 'in a query string: https://example.com/?to=<redacted-email>&x=1'
    printf '%s\n' 'two on a line: <redacted-email>, <redacted-email>'
  } >"$TEST_TMP/expected.txt"

  assert_status 0 "$scrub" --fix "$f"
  assert_same_file "$TEST_TMP/expected.txt" "$f" "--fix did not mask exactly the addresses"
}

# Covers: DEL-06
test_scrub_leaves_things_that_are_not_addresses_alone() {
  new_temp_dir
  local f="$TEST_TMP/not-addresses.txt"
  {
    printf '%s\n' 'npm i -D @types/node @vue/test-utils'
    printf '%s\n' 'ping @ somebody, or "@ " in a sentence'
    printf '%s\n' 'pin lodash@4.17.21 and typescript@latest'
    printf '%s\n' 'plugin typescript-lsp@claude-plugins-official'
    printf '%s\n' 'ssh user@localhost'
    printf '%s\n' '@mention at the start of a line'
    printf '%s\n' 'a domain with no local part: only for @example.com users'
  } >"$f"
  cp "$f" "$TEST_TMP/original.txt"

  assert_status 0 "$scrub" --check "$f"
  assert_status 0 "$scrub" --fix "$f"
  assert_same_file "$TEST_TMP/original.txt" "$f" "--fix changed text that holds no address"
}

# Covers: DEL-06
test_scrub_masks_tokens() {
  new_temp_dir
  local f="$TEST_TMP/tokens.txt"
  {
    printf '%s\n' "anthropic: ANTHROPIC_API_KEY=$(anthropic_key)"
    printf '%s\n' "github classic: $(github_classic_token)"
    printf '%s\n' "github fine-grained: token $(github_fine_grained_token) end"
    printf '%s\n' "aws: id=$(aws_access_key)"
    printf '%s\n' "bearer: Authorization: Bearer $(bearer_body)"
    printf '%s\n' "slack: $(slack_token)"
    printf '%s\n' 'before the key'
    pem_block
    printf '%s\n' 'after the key'
  } >"$f"
  {
    printf '%s\n' 'anthropic: ANTHROPIC_API_KEY=<redacted-token>'
    printf '%s\n' 'github classic: <redacted-token>'
    printf '%s\n' 'github fine-grained: token <redacted-token> end'
    printf '%s\n' 'aws: id=<redacted-token>'
    printf '%s\n' 'bearer: Authorization: Bearer <redacted-token>'
    printf '%s\n' 'slack: <redacted-token>'
    printf '%s\n' 'before the key'
    printf '%s\n' '<redacted-private-key>'
    printf '%s\n' 'after the key'
  } >"$TEST_TMP/expected.txt"

  assert_status 1 "$scrub" --check "$f"
  assert_eq "$f:1: anthropic-token
$f:2: github-token
$f:3: github-token
$f:4: aws-key
$f:5: bearer-token
$f:6: slack-token
$f:8: private-key
scrub-sessions: 7 findings in 1 of 1 files; run scripts/scrub-sessions --fix" "$OUTPUT"

  assert_status 0 "$scrub" --fix "$f"
  assert_same_file "$TEST_TMP/expected.txt" "$f" "--fix did not mask exactly the tokens"
}

# Covers: DEL-06
test_scrub_masks_variants_of_the_documented_patterns() {
  new_temp_dir
  local f="$TEST_TMP/variants.txt"
  {
    printf '%s\n' "the scheme is case-insensitive: authorization: bearer $(bearer_body)"
    printf '%s%s\n' '-----BEGIN ' 'PGP PRIVATE KEY BLOCK-----'
    repeat_char P 64
    echo
    printf '%s%s\n' '-----END ' 'PGP PRIVATE KEY BLOCK-----'
    printf '%s\n' 'a sed command, escaped twice: s/jane@example\\.com/x/'
  } >"$f"
  {
    printf '%s\n' 'the scheme is case-insensitive: authorization: bearer <redacted-token>'
    printf '%s\n' '<redacted-private-key>'
    printf '%s\n' 'a sed command, escaped twice: s/<redacted-email>/x/'
  } >"$TEST_TMP/expected.txt"

  assert_status 0 "$scrub" --fix "$f"
  assert_same_file "$TEST_TMP/expected.txt" "$f" "--fix did not mask exactly the variants"
}

# Covers: DEL-06
test_scrub_leaves_documentation_mentions_of_tokens_alone() {
  new_temp_dir
  local f="$TEST_TMP/docs.txt"
  {
    printf '%s\n' 'Tokens covered: Anthropic sk-ant-…, GitHub gh[pousr]_… and github_pat_…, AWS'
    printf '%s\n' 'AKIA…, Bearer …, Slack xox…, private-key blocks.'
    printf '%s\n' 'Too short to be a key: sk-ant-api03, xoxb-123, Bearer abc, ghp_abc'
    printf '%s\n' "One character too long for an AWS id: AKIA$(repeat_char Q 17)"
    printf '%s%s\n' '-----BEGIN ' 'PRIVATE KEY----- is only a header when no footer follows'
  } >"$f"
  cp "$f" "$TEST_TMP/original.txt"

  assert_status 0 "$scrub" --check "$f"
  assert_status 0 "$scrub" --fix "$f"
  assert_same_file "$TEST_TMP/original.txt" "$f" "--fix altered a documentation mention"
}

# Covers: DEL-06
test_scrub_keeps_allowlisted_addresses() {
  new_temp_dir
  local f="$TEST_TMP/allowlisted.txt"
  {
    printf '%s\n' 'Co-Authored-By: Claude <noreply@anthropic.com>'
    printf '%s\n' 'any case: NoReply@Anthropic.com and A@EVIL.COM'
    printf '%s\n' 'fixture: a@evil.com'
    printf '%s\n' 'regex-escaped: a@evil\.com'
  } >"$f"
  cp "$f" "$TEST_TMP/original.txt"

  assert_status 0 "$scrub" --check "$f"
  assert_status 0 "$scrub" --fix "$f"
  assert_same_file "$TEST_TMP/original.txt" "$f" "--fix touched an allowlisted address"

  # The allowlist matches whole addresses: a longer address that merely contains an
  # allowed one is still masked, and so is a personal address on the same line.
  {
    printf '%s\n' 'kept a@evil.com, masked ba@evil.com and jane@example.com'
    printf '%s\n' 'kept noreply@anthropic.com, masked a@evil.com.example.org'
  } >"$f"
  {
    printf '%s\n' 'kept a@evil.com, masked <redacted-email> and <redacted-email>'
    printf '%s\n' 'kept noreply@anthropic.com, masked <redacted-email>'
  } >"$TEST_TMP/expected.txt"
  assert_status 0 "$scrub" --fix "$f"
  assert_same_file "$TEST_TMP/expected.txt" "$f" "the allowlist is not an exact match"
}

# Covers: DEL-06
test_scrub_check_fails_on_findings() {
  new_temp_dir
  local f="$TEST_TMP/session.txt"
  {
    printf '%s\n' 'line one is clean'
    printf '%s\n' 'mail jane.doe@example.com for details'
    printf '%s\n' 'nothing here'
    printf '%s\n' "export ANTHROPIC_API_KEY=$(anthropic_key)"
    printf '%s\n' 'between'
    pem_block
    printf '%s\n' 'after the key block'
    printf '%s\n' "curl -H 'Authorization: Bearer $(bearer_body)' ops@mail.example.org"
  } >"$f"
  cp "$f" "$TEST_TMP/original.txt"

  assert_status 1 "$scrub" --check "$f"
  # One line per finding, with the line number counted in the original file (the key
  # block spans four lines), and a summary line.
  assert_eq "$f:2: email
$f:4: anthropic-token
$f:6: private-key
$f:11: bearer-token
$f:11: email
scrub-sessions: 5 findings in 1 of 1 files; run scripts/scrub-sessions --fix" "$OUTPUT"
  assert_same_file "$TEST_TMP/original.txt" "$f" "--check modified the file"

  # CI logs are public: the output carries no part of what was found.
  assert_not_contains "$OUTPUT" 'jane.doe'
  assert_not_contains "$OUTPUT" 'ops@'
  assert_not_contains "$OUTPUT" "$(repeat_char k 10)"
  assert_not_contains "$OUTPUT" "$(repeat_char M 10)"
  assert_not_contains "$OUTPUT" "$(repeat_char c 10)"

  # After --fix the same check is clean.
  assert_status 0 "$scrub" --fix "$f"
  assert_status 0 "$scrub" --check "$f"
  assert_eq "scrub-sessions: clean (1 files checked)" "$OUTPUT"
}

# Covers: DEL-06
test_scrub_check_recurses_into_directories() {
  new_temp_dir
  mkdir -p "$TEST_TMP/dir/nested"
  printf '%s\n' 'clean' >"$TEST_TMP/dir/a.txt"
  printf '%s\n' 'clean too' >"$TEST_TMP/dir/nested/b.txt"
  assert_status 0 "$scrub" --check "$TEST_TMP/dir"
  assert_eq "scrub-sessions: clean (2 files checked)" "$OUTPUT"

  printf '%s\n' 'clean' 'but not here: jane@example.com' >"$TEST_TMP/dir/nested/b.txt"
  assert_status 1 "$scrub" --check "$TEST_TMP/dir"
  assert_contains "$OUTPUT" "$TEST_TMP/dir/nested/b.txt:2: email"
  assert_not_contains "$OUTPUT" "$TEST_TMP/dir/a.txt"
}

# Covers: DEL-06
test_scrub_defaults_to_ai_sessions_at_the_repo_root() {
  new_temp_dir
  # A copy of the script and its allowlist in a fake repo, so the test does not depend
  # on the real exports. It runs from another directory: the default path is relative
  # to the script, not to the working directory.
  mkdir -p "$TEST_TMP/repo/scripts" "$TEST_TMP/repo/ai-sessions" "$TEST_TMP/elsewhere"
  cp "$scrub" "$REPO_ROOT/scripts/scrub-allowlist.txt" "$TEST_TMP/repo/scripts/"
  printf '%s\n' 'mail jane@example.com' >"$TEST_TMP/repo/ai-sessions/00-demo.txt"

  assert_status 1 run_in "$TEST_TMP/elsewhere" "$TEST_TMP/repo/scripts/scrub-sessions" --check
  assert_contains "$OUTPUT" "ai-sessions/00-demo.txt:1: email"
  assert_status 0 run_in "$TEST_TMP/elsewhere" "$TEST_TMP/repo/scripts/scrub-sessions" --fix
  assert_eq 'mail <redacted-email>' "$(<"$TEST_TMP/repo/ai-sessions/00-demo.txt")"
}

# Covers: DEL-06
test_scrub_fix_masks_an_address_that_follows_a_token_directly() {
  new_temp_dir
  local f="$TEST_TMP/glued.txt"
  # The token hides the address from the first pass; once the marker stands in for the
  # token, the second pass finds it. One --fix must still leave the file clean.
  {
    printf '%s\n' "$(slack_token).jane@example.com"
    pem_block | sed '$ s/$/ops@example.org/'
  } >"$f"
  {
    printf '%s\n' '<redacted-token><redacted-email>'
    printf '%s\n' '<redacted-private-key><redacted-email>'
  } >"$TEST_TMP/expected.txt"

  assert_status 0 "$scrub" --fix "$f"
  assert_same_file "$TEST_TMP/expected.txt" "$f" "--fix left an address that was glued to a token"
  assert_status 0 "$scrub" --check "$f"
}

# Covers: DEL-06
# gitleaks reads "oauth2 v0.37.0 h1:<hash>" as an API key, and the export's terminal
# wraps a hash over two or three lines. The fake hashes are assembled here, 43 base64
# characters and "=", like a real one.
test_scrub_masks_go_sum_hashes_on_their_module_lines() {
  new_temp_dir
  local h p f="$TEST_TMP/gosum.txt"
  h="$(repeat_char a 20)$(repeat_char B 23)="
  # A "+" at index 24, so a wrapped line can start with a hash character "+".
  p="$(repeat_char c 24)+$(repeat_char D 18)="
  {
    printf '%s\n' "      154  golang.org/x/oauth2 v0.37.0 h1:$h"
    printf '%s\n' "      48  github.com/felixge/httpsnoop v1.0.4 h1:${h:0:24}"
    printf '%s\n' "          ${h:24}   "
    printf '%s\n' "      1 +github.com/prometheus/client_golang v1.25.0/go.mod h1:${h:0:30}"
    printf '%s\n' "        +${h:30}"
    printf '%s\n' "  1579 -      154  golang.org/x/oauth2 v0.37.0 h1:${h:0:19}"
    printf '%s\n' "           -${h:19:12}"
    printf '%s\n' "           ${h:31}"
    printf '%s\n' "      9  google.golang.org/api v0.189.0-20240101-abc h1:${p:0:24}"
    printf '%s\n' "          ${p:24}"
    printf '%s\n' "  golang.org/x/net v0.63.0 h1:$h"
    printf '%s\n' "    ZZZZ="
    printf '%s\n' "         +61/go.mod h1:$h"
    printf '%s\n' "           h1:$h"
    printf '%s\n' "  golang.org/x/text v0.31.0 h1:${h:0:10}…"
    printf '%s\n' "  cut off: h1:${h:0:10}…"
    printf '%s\n' '  --font-size-h1: 1.75rem;'
    printf '%s\n' 'a:hover, h1:hover { color: red }'
    printf '%s\n' 'release v1.2.3 h1:'
  } >"$f"
  {
    printf '%s\n' "      154  golang.org/x/oauth2 v0.37.0 h1:<go.sum-hash>"
    printf '%s\n' "      48  github.com/felixge/httpsnoop v1.0.4 h1:<go.sum-hash>"
    printf '%s\n' "             "
    printf '%s\n' "      1 +github.com/prometheus/client_golang v1.25.0/go.mod h1:<go.sum-hash>"
    printf '%s\n' "        +"
    printf '%s\n' "  1579 -      154  golang.org/x/oauth2 v0.37.0 h1:<go.sum-hash>"
    printf '%s\n' "           -"
    printf '%s\n' "           "
    printf '%s\n' "      9  google.golang.org/api v0.189.0-20240101-abc h1:<go.sum-hash>"
    printf '%s\n' "          "
    printf '%s\n' "  golang.org/x/net v0.63.0 h1:<go.sum-hash>"
    printf '%s\n' "    ZZZZ="
    printf '%s\n' "         +61/go.mod h1:<go.sum-hash>"
    printf '%s\n' "           h1:<go.sum-hash>"
    printf '%s\n' "  golang.org/x/text v0.31.0 h1:<go.sum-hash>…"
    printf '%s\n' "  cut off: h1:${h:0:10}…"
    printf '%s\n' '  --font-size-h1: 1.75rem;'
    printf '%s\n' 'a:hover, h1:hover { color: red }'
    printf '%s\n' 'release v1.2.3 h1:'
  } >"$TEST_TMP/expected.txt"

  assert_status 1 "$scrub" --check "$f"
  assert_contains "$OUTPUT" "$f:1: go-sum-hash"
  assert_contains "$OUTPUT" "$f:4: go-sum-hash"
  assert_contains "$OUTPUT" "$f:9: go-sum-hash"
  assert_contains "$OUTPUT" "9 findings in 1 of 1 files"
  assert_status 0 "$scrub" --fix "$f"
  assert_same_file "$TEST_TMP/expected.txt" "$f" "--fix did not mask exactly the go.sum hashes"
  assert_status 0 "$scrub" --check "$f"
  assert_status 0 "$scrub" --fix "$f"
  assert_contains "$OUTPUT" "nothing to fix"
}

# Covers: DEL-06
test_scrub_fix_is_idempotent_and_reports_replacements_per_changed_file() {
  new_temp_dir
  mkdir -p "$TEST_TMP/dir"
  printf '%s\n' 'nothing to hide' >"$TEST_TMP/dir/clean.txt"
  {
    printf '%s\n' 'jane@example.com and ops@example.org'
    printf '%s\n' "key $(slack_token)"
    printf '%s\n' 'Co-Authored-By: Claude <noreply@anthropic.com>'
  } >"$TEST_TMP/dir/dirty.txt"
  chmod 640 "$TEST_TMP/dir/dirty.txt"

  assert_status 0 "$scrub" --fix "$TEST_TMP/dir"
  assert_contains "$OUTPUT" "fixed $TEST_TMP/dir/dirty.txt: 3 replacements"
  assert_not_contains "$OUTPUT" "clean.txt"
  assert_contains "$OUTPUT" "scrub-sessions: 3 replacements in 1 of 2 files"
  find "$TEST_TMP/dir/dirty.txt" -perm 640 | grep -q . || fail "--fix changed the file permissions"

  cp "$TEST_TMP/dir/dirty.txt" "$TEST_TMP/after-first-run.txt"
  assert_status 0 "$scrub" --fix "$TEST_TMP/dir"
  assert_eq "scrub-sessions: nothing to fix (2 files scanned)" "$OUTPUT"
  assert_same_file "$TEST_TMP/after-first-run.txt" "$TEST_TMP/dir/dirty.txt" "a second --fix changed the file"
  assert_status 0 "$scrub" --check "$TEST_TMP/dir"
}

# Covers: DEL-06
test_scrub_rejects_unknown_flags_and_a_missing_mode() {
  new_temp_dir
  local args out err code
  for args in '--bogus' '' '--fix --check' '--check --bogus'; do
    code=0
    # shellcheck disable=SC2086 # the words of $args are separate arguments on purpose
    out="$("$scrub" $args 2>"$TEST_TMP/stderr")" || code=$?
    err="$(<"$TEST_TMP/stderr")"
    assert_eq 2 "$code" "exit code for: $args"
    assert_eq '' "$out" "usage must go to stderr, not stdout, for: $args"
    assert_contains "$err" 'Usage: scripts/scrub-sessions' "no usage on stderr for: $args"
  done

  assert_status 2 "$scrub" --check "$TEST_TMP/does-not-exist"
  assert_contains "$OUTPUT" 'no such file or directory'
}

# Covers: DEL-06
test_scrub_allowlist_holds_the_documented_entries_as_bare_addresses() {
  local allowlist="$REPO_ROOT/scripts/scrub-allowlist.txt" entries
  grep -qxF 'noreply@anthropic.com' "$allowlist" || fail "noreply@anthropic.com is not allowlisted"
  grep -qxF 'a@evil.com' "$allowlist" || fail "a@evil.com is not allowlisted"
  # Every other non-comment line must stay a bare address, one per line.
  entries="$(grep -vE '^[[:space:]]*(#|$)' "$allowlist" | grep -vE '^[^[:space:]@]+@[^[:space:]@]+\.[A-Za-z]+$' || true)"
  assert_eq '' "$entries" "allowlist lines that are not a bare address"
}
