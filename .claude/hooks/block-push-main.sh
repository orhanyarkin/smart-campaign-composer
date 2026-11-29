#!/usr/bin/env bash
# PreToolUse hook for Bash (TOOL-10, D-18). Claude works through pull requests: it pushes
# its own work branch, opens a pull request, and the user merges. This hook blocks a
# `git push` when
#   - the branch checked out in the command's working directory is main, or no branch is
#     checked out (a detached HEAD), or
#   - the push names main as its target (`git push origin main`, `HEAD:main`,
#     `refs/heads/main`).
# `gh pr merge` is blocked by permissions.deny in settings.json. The hook binds Claude
# only: the user can still push to main, for example a session export.
#
# Exit 2 blocks the command and shows the reason to Claude. It fails closed: if jq is
# missing or the input cannot be read, every command is blocked.
#
# This is a guardrail against accidents, not a sandbox. It reads the branch of the
# directory the command starts in, so `cd other && git push` or `git -C other push`
# is judged by the starting directory, and a command built to hide `git push` gets past
# it. GitHub branch protection would be the real gate; it is not available for this
# private repository on the free plan (D-18).
#
# It uses only bash builtins plus jq and git.
set -uo pipefail

block() {
  printf 'Blocked by .claude/hooks/block-push-main.sh: %s\n' "$1" >&2
  exit 2
}

if ! command -v jq >/dev/null 2>&1; then
  block "jq is needed to inspect Bash commands and was not found. Install jq (for example 'apt install jq' or 'brew install jq'). Until then every Bash command is blocked."
fi

IFS= read -r -d '' input || true
if ! command="$(jq -er '.tool_input.command' <<<"$input" 2>/dev/null)"; then
  block "could not read tool_input.command from the hook input."
fi

# `git`, then any global options (`-C dir`, `-c key=value`, `--no-pager`, ...), then
# the word `push`. `git log --grep push` or a commit message about pushing do not match.
git_push='(^|[^A-Za-z0-9_./-])git(([[:space:]]+-[Cc][[:space:]]+[^[:space:]]+)|([[:space:]]+-[^[:space:]]+))*[[:space:]]+push([[:space:]]|$)'
if [[ ! "$command" =~ $git_push ]]; then
  exit 0
fi

# The arguments of this push, up to the next command separator, must not name main.
rest="${command#*"${BASH_REMATCH[0]}"}"
rest="${rest%%[;&|]*}"
names_main='(^|[[:space:]:+])(refs/heads/)?main([[:space:]]|$)'
if [[ " $rest " =~ $names_main ]]; then
  block "the push targets main. Claude pushes only its own work branch and opens a pull request; the user merges."
fi

dir="$(jq -r '.cwd // empty' <<<"$input" 2>/dev/null)"
dir="${dir:-${CLAUDE_PROJECT_DIR:-$PWD}}"
if ! git -C "$dir" rev-parse --git-dir >/dev/null 2>&1; then
  # Not a repository: the push itself will fail, and there is no branch to judge.
  exit 0
fi
if ! branch="$(git -C "$dir" symbolic-ref --quiet --short HEAD 2>/dev/null)"; then
  block "no branch is checked out (detached HEAD), so the push target is unclear. Switch to a work branch first."
fi
if [[ "$branch" == main ]]; then
  block "the current branch is main. Create a work branch (git switch -c <name>), push that, and open a pull request; the user merges."
fi

exit 0
