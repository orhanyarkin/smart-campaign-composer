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

# Covers: TOOL-10
test_claude_settings_blocks_merge_and_push_to_main() {
  local rule
  # The user merges pull requests; Claude never does, and never pushes to main.
  for rule in 'Bash(gh pr merge*)' 'Bash(git push origin main*)' 'Bash(git push origin HEAD:main*)'; do
    jq -e --arg r "$rule" '.permissions.deny | index($r) != null' "$settings" >/dev/null ||
      fail "permissions.deny is missing $rule"
  done
  # Nothing allows them back.
  if jq -e '(.permissions.allow // []) | map(select(test("gh pr merge|git push"))) | length > 0' \
    "$settings" >/dev/null; then
    fail "permissions.allow must not allow merges or pushes"
  fi
}

# Covers: TOOL-07
test_security_guidance_under_8kb() {
  local size
  size="$(wc -c <"$REPO_ROOT/.claude/claude-security-guidance.md")"
  ((size < 8192)) || fail "the security guidance is $size bytes; the limit is 8192"
}

reviewer="$REPO_ROOT/.claude/agents/slice-reviewer.md"
ux_reviewer="$REPO_ROOT/.claude/agents/ux-reviewer.md"

# frontmatter_value file key: prints one key's value from an agent's YAML frontmatter.
frontmatter_value() {
  awk -v key="$2" '
    NR == 1 && $0 == "---" { in_fm = 1; next }
    in_fm && $0 == "---" { exit }
    in_fm && index($0, key ":") == 1 { sub("^" key ":[ \t]*", ""); print; exit }
  ' "$1"
}

# assert_read_only_agent file name: the agent lists only Read, Grep and Glob, keeps its
# permission mode, and has the expected name.
assert_read_only_agent() {
  local file="$1" name="$2" tools tool list
  [[ -f "$file" ]] || fail "missing $file"
  tools="$(frontmatter_value "$file" tools)"
  # Without a tools line the agent would inherit every tool, writes included.
  [[ -n "$tools" ]] || fail "$name must list its tools explicitly"
  IFS=',' read -ra list <<<"$tools"
  for tool in "${list[@]}"; do
    tool="${tool//[[:space:]]/}"
    case "$tool" in
      Read | Grep | Glob) ;;
      *) fail "$name may use only Read, Grep and Glob; it lists: $tool" ;;
    esac
  done
  assert_eq "" "$(frontmatter_value "$file" permissionMode)" "$name must not change its permission mode"
  assert_eq "$name" "$(frontmatter_value "$file" name)"
}

# Covers: TOOL-09
test_reviewer_agent_is_read_only() {
  assert_read_only_agent "$reviewer" slice-reviewer
}

# Covers: TOOL-09
test_reviewer_agent_prompt_covers_the_review_scope() {
  local body needle
  body="$(<"$reviewer")"
  for needle in "docs/SPEC.md" "Covers:" "CLAUDE.md" ".claude/claude-security-guidance.md" \
    "DECISIONS.md" "blocker" "major" "minor" "must not change it" "Never read" \
    "still matches §7.3 (TOOL-07)" "Unneeded complexity"; do
    assert_contains "$body" "$needle" "the reviewer prompt does not cover: $needle"
  done
}

# Covers: TOOL-11
test_ux_reviewer_agent_is_read_only() {
  assert_read_only_agent "$ux_reviewer" ux-reviewer
}

# Covers: TOOL-11
test_ux_reviewer_prompt_judges_screens_for_the_marketer() {
  local body needle
  body="$(<"$ux_reviewer")"
  # It judges screenshots as the marketer sees them, never the code, against the
  # project's rules, and reports by severity what it could and could not check.
  for needle in "A marketer" "not technical" "docs/CASE.md" "section 4.1 of \`docs/SPEC.md\`" \
    ".claude/skills/ui-taste/SKILL.md" "a manifest" "Do not read the Vue or Go code" \
    "Language" "Truth" "Hierarchy and rhythm" "Alignment" "Each width on its own" "States" \
    "no rule yet" "blocker" "major" "minor" "could not check" "must not" "Never read"; do
    assert_contains "$body" "$needle" "the ux-reviewer prompt does not cover: $needle"
  done
}
