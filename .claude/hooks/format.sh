#!/usr/bin/env bash
# PostToolUse hook for Edit and Write (TOOL-03). Formats the edited file:
# - .go with gofmt;
# - .ts and .vue with the project's pinned prettier in web/node_modules/.bin.
# Other files are left untouched.
#
# If a needed tool is missing, it says which one and how to install it, and exits 2
# so Claude sees the message. It never silently does nothing. CI lint stays the gate.
set -uo pipefail

report() {
  printf 'format hook (.claude/hooks/format.sh): %s\n' "$1" >&2
  exit 2
}

if ! command -v jq >/dev/null 2>&1; then
  report "jq is needed to read the hook input and was not found. Install jq (for example 'apt install jq' or 'brew install jq')."
fi

IFS= read -r -d '' input || true
file="$(jq -r '.tool_input.file_path // empty' <<<"$input" 2>/dev/null)" ||
  report "could not read tool_input.file_path from the hook input."
if [[ -z "$file" || ! -f "$file" ]]; then
  exit 0
fi

project_dir="${CLAUDE_PROJECT_DIR:-$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)}"

case "$file" in
  *.go)
    command -v gofmt >/dev/null 2>&1 ||
      report "gofmt was not found, so $file was not formatted. Install Go 1.27 (https://go.dev/dl/) and put its bin directory on PATH."
    out="$(gofmt -w "$file" 2>&1)" || report "gofmt failed on $file: $out"
    ;;
  *.ts | *.vue)
    prettier="$project_dir/web/node_modules/.bin/prettier"
    [[ -x "$prettier" ]] ||
      report "prettier was not found at web/node_modules/.bin/prettier, so $file was not formatted. Run 'npm ci' in web/ to install the pinned version."
    out="$("$prettier" --log-level warn --write "$file" 2>&1)" || report "prettier failed on $file: $out"
    ;;
esac

exit 0
