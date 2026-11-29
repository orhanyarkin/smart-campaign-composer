#!/usr/bin/env bash
# PreToolUse hook for Bash (TOOL-10, D-18). Claude works through pull requests: it pushes
# its own work branch, opens a pull request, and the user merges. This hook blocks a
# command that contains `git push` when
#   - the branch checked out in the command's working directory is main, or no branch is
#     checked out (a detached HEAD);
#   - the command names main anywhere as a word (`origin main`, `HEAD:main`, `'main'`,
#     `refs/heads/main`), not only as the push's target;
#   - the command also switches branch (`git switch`, `git checkout`), so the branch it
#     pushes from is not the one checked out now; or
#   - the push covers every branch (`--all`, `--mirror`, a `*` refspec).
# `gh pr merge` is blocked by permissions.deny in settings.json. The hook binds Claude
# only: the user can still push to main, for example a session export.
#
# In doubt it blocks (D-16): a command that pushes and only mentions main elsewhere, such
# as `git push && git log main` or `gh pr create --base main` on the next line, is
# blocked too. So `git push` runs as a Bash command of its own (CLAUDE.md).
#
# Exit 2 blocks the command and shows the reason to Claude. It fails closed: if jq is
# missing or the input cannot be read, every command is blocked.
#
# This is a guardrail against accidents, not a sandbox. It reads the branch of the
# directory the command starts in, so `cd other && git push` or `git -C other push` is
# judged by the starting directory, and a command built to hide `git push` gets past it.
# GitHub branch protection would be the real gate; on GitHub Free it is available only
# in public repositories, so it comes when this repository goes public (D-18).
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

# `git`, then any global options (`-C dir`, `-c key=value`, `--no-pager`, ...), then the
# subcommand. `git log --grep push`, `git stash push` or a commit message about pushing
# do not match `push`.
git_sub() { # SUBCOMMAND_ALTERNATIVES
  printf '%s' '(^|[^A-Za-z0-9_./-])git(([[:space:]]+-[Cc][[:space:]]+[^[:space:]]+)|([[:space:]]+-[^[:space:]]+))*[[:space:]]+('"$1"')([[:space:]]|$)'
}
git_push="$(git_sub push)"
if [[ ! "$command" =~ $git_push ]]; then
  exit 0
fi

names_main='(^|[^A-Za-z0-9_./-])(refs/heads/)?main([^A-Za-z0-9_./-]|$)'
if [[ "$command" =~ $names_main ]]; then
  block "the command pushes and names main. Claude pushes only its own work branch and opens a pull request; the user merges. Run 'git push' as a command of its own (gh pr create needs no --base: it defaults to the repository's default branch)."
fi

switches="$(git_sub 'switch|checkout')"
if [[ "$command" =~ $switches ]]; then
  block "the command pushes and also switches branch, so it may push another branch than the one checked out now. Switch first, then push in a command of its own."
fi

every_branch='(^|[[:space:]])--(all|mirror)([[:space:]=]|$)'
if [[ "$command" =~ $every_branch || "$command" == *'*'* ]]; then
  block "the push may cover every branch (--all, --mirror or a '*' refspec), main included. Push the work branch by name."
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
