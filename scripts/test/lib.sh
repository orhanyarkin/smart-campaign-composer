# Shared helpers for the shell tests. scripts/test/run.sh sources this file before
# each test file.
# shellcheck shell=bash

# fail prints its arguments and stops the current test.
fail() {
  printf '    %s\n' "$@" >&2
  exit 1
}

assert_eq() { # expected actual [message]
  [[ "$1" == "$2" ]] || fail "${3:-values differ}" "expected: $1" "actual:   $2"
}

assert_contains() { # haystack needle [message]
  [[ "$1" == *"$2"* ]] || fail "${3:-missing text}" "expected to contain: $2" "actual: $1"
}

assert_not_contains() { # haystack needle [message]
  [[ "$1" != *"$2"* ]] || fail "${3:-unexpected text}" "expected not to contain: $2" "actual: $1"
}

# assert_status runs a command and checks its exit code. The command's combined
# stdout and stderr are left in $OUTPUT.
assert_status() { # expected_code command...
  local expected="$1"
  shift
  local code=0
  OUTPUT="$("$@" 2>&1)" || code=$?
  [[ "$code" == "$expected" ]] || fail "exit code: expected $expected, got $code" "command: $*" "output: $OUTPUT"
}

# new_temp_dir sets $TEST_TMP to a fresh directory that is removed when the test ends.
# Each test runs in its own process, so the EXIT trap belongs to that test alone.
new_temp_dir() {
  TEST_TMP="$(mktemp -d)"
  trap 'rm -rf "$TEST_TMP"' EXIT
}
