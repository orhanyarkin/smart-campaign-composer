#!/usr/bin/env bash
# Runs the shell tests: every test_* function in scripts/test/*_test.sh, each in a
# fresh bash process with errexit and pipefail on, from the repo root.
#
# Usage: scripts/test/run.sh [-k substring] [file...]
set -uo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
export REPO_ROOT
test_dir="$REPO_ROOT/scripts/test"

filter=""
files=()
while (($# > 0)); do
  case "$1" in
    -k)
      filter="${2:?-k needs a substring}"
      shift 2
      ;;
    *)
      files+=("$1")
      shift
      ;;
  esac
done
if ((${#files[@]} == 0)); then
  files=("$test_dir"/*_test.sh)
fi

passed=0
failed=0
for file in "${files[@]}"; do
  mapfile -t tests < <(grep -oE '^test_[A-Za-z0-9_]+\(\)' "$file" | tr -d '()')
  for t in "${tests[@]}"; do
    if [[ -n "$filter" && "$t" != *"$filter"* ]]; then
      continue
    fi
    # A separate process, not a subshell inside an if: bash ignores errexit in a
    # condition, and a test must stop at its first failing command.
    out="$(cd "$REPO_ROOT" && bash -eo pipefail -c \
      'source "$1"; source "$2"; "$3"' _ "$test_dir/lib.sh" "$file" "$t" 2>&1)"
    code=$?
    name="$(basename "$file" .sh)::$t"
    if ((code == 0)); then
      passed=$((passed + 1))
      printf 'ok   %s\n' "$name"
    else
      failed=$((failed + 1))
      printf 'FAIL %s\n%s\n' "$name" "$out"
    fi
  done
done

printf '\n%d passed, %d failed\n' "$passed" "$failed"
if ((passed + failed == 0)); then
  echo "no tests ran" >&2
  exit 1
fi
((failed == 0))
