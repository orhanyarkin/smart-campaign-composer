#!/usr/bin/env bash
# PreToolUse hook for Bash (TOOL-02). Blocks commands that touch .env or .env.*
# (reading, copying, sourcing or writing it), `docker compose config`, which prints the
# interpolated environment, and the commands that print a running container's
# environment, where compose has put the values from .env: `docker inspect` (and
# `docker container inspect`), `env` or `printenv` run through `docker exec`,
# `docker compose exec` or `docker compose run`, and any /proc/*/environ.
# .env.example is allowed.
#
# Exit 2 blocks the command and shows the reason to Claude. The hook fails closed:
# if jq is missing or the input cannot be parsed, the command is blocked.
#
# This is a guardrail against accidents, not a sandbox: a command built to hide the
# file name (variables, quoting tricks, another interpreter) gets past it.
#
# In doubt it blocks (D-16): it reads the whole command text and does not try to tell
# data from code, so a commit message or heredoc that only names .env is blocked too.
# No file is written with a Bash heredoc and commit messages go through
# `git commit -F <file>` (CLAUDE.md), which avoids those false alarms.
#
# It uses only bash builtins plus jq, so it still runs with a minimal PATH.
set -uo pipefail

block() {
  printf 'Blocked by .claude/hooks/block-env-bash.sh: %s\n' "$1" >&2
  exit 2
}

if ! command -v jq >/dev/null 2>&1; then
  block "jq is needed to inspect Bash commands and was not found. Install jq (for example 'apt install jq' or 'brew install jq'). Until then every Bash command is blocked."
fi

IFS= read -r -d '' input || true
if ! command="$(jq -er '.tool_input.command' <<<"$input" 2>/dev/null)"; then
  block "could not read tool_input.command from the hook input."
fi

compose_config='(^|[^A-Za-z0-9_-])docker(-| +)compose([[:space:]]+[^|;&[:space:]]+)*[[:space:]]+config([[:space:]]|$)'
if [[ "$command" =~ $compose_config ]]; then
  block "'docker compose config' prints the interpolated environment, which can include values from .env."
fi

docker_inspect='(^|[^A-Za-z0-9_-])docker([[:space:]]+container)?[[:space:]]+inspect([[:space:]]|$)'
if [[ "$command" =~ $docker_inspect ]]; then
  block "'docker inspect' prints a container's environment, which can include values from .env. Use 'docker compose ps' for health."
fi

# env or printenv as a word after exec/run: followed by a space, a pipe, a separator, a
# redirection or a quote (`env|grep X`, `printenv;`, `env>out`, `sh -c "env"`).
container_env='(^|[^A-Za-z0-9_-])docker((-| +)compose)?([[:space:]]+[^|;&]*)?[[:space:]](exec|run)[[:space:]]([^|;&]*[[:space:]/"'\''])?(env|printenv)([[:space:]|;&<>)"'\'']|$)'
proc_environ='/proc/[^[:space:]]*/environ'
if [[ "$command" =~ $container_env || "$command" =~ $proc_environ ]]; then
  block "the command prints a container's environment, which can include values from .env."
fi

# Drop the allowed template first, then look for any remaining .env path token:
# .env, .env.local, ./.env, dir/.env, .env* and so on. process.env or .envrc do not match.
without_example="${command//.env.example/}"
env_path='(^|[^A-Za-z0-9_.-])\.env(\.[A-Za-z0-9_-]+)?([^A-Za-z0-9_-]|$)'
if [[ "$without_example" =~ $env_path ]]; then
  block "the command touches .env or .env.*, which hold secrets and stay out of the session. .env.example is allowed; config changes go there."
fi

exit 0
