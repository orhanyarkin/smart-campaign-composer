# Tests for the checked-in Claude Code configuration under .claude/.
# shellcheck shell=bash

settings="$REPO_ROOT/.claude/settings.json"

# Covers: TOOL-01
test_claude_settings_keeps_secret_deny_rules() {
  local rule
  for rule in 'Read(.env)' 'Read(.env.*)' 'Edit(.env)' 'Edit(.env.*)' \
    'Read(*.pem)' 'Read(*.key)' 'Edit(*.pem)' 'Edit(*.key)' \
    'Bash(git push --force*)' 'Bash(git push -f*)' 'Bash(git push * --force*)' \
    'Bash(git push * -f*)' 'Bash(git push * +*)'; do
    jq -e --arg r "$rule" '.permissions.deny | index($r) != null' "$settings" >/dev/null ||
      fail "permissions.deny is missing $rule"
  done

  # .env.example stays readable and editable: the deny list carries the "!" exception
  # for both tools and never names the file without it.
  for rule in 'Read(!.env.example)' 'Edit(!.env.example)'; do
    jq -e --arg r "$rule" '.permissions.deny | index($r) != null' "$settings" >/dev/null ||
      fail "permissions.deny is missing the exception $rule"
  done
  for rule in 'Read(.env.example)' 'Edit(.env.example)'; do
    jq -e --arg r "$rule" '(.permissions.deny | index($r)) == null' "$settings" >/dev/null ||
      fail "permissions.deny blocks .env.example: $rule"
  done
}

# Covers: TOOL-07
test_security_guidance_under_8kb() {
  local size
  size="$(wc -c <"$REPO_ROOT/.claude/claude-security-guidance.md")"
  ((size < 8192)) || fail "the security guidance is $size bytes; the limit is 8192"
}
