# Tests for the project ui-taste skill (TOOL-08).
# shellcheck shell=bash

skill="$REPO_ROOT/.claude/skills/ui-taste/SKILL.md"
tokens="$REPO_ROOT/web/src/styles/tokens.css"

# custom_properties FILE FENCED: prints "selectors|name|value" for every CSS custom
# property in FILE, where selectors is the chain of rules around it (for example
# "@media (prefers-reduced-motion: reduce) > :root"). With FENCED=yes it reads only the
# ```css blocks of a Markdown file. Comments are skipped, also across lines.
custom_properties() {
  awk -v fenced="$2" '
    fenced == "yes" && /^```css[[:space:]]*$/ { inside = 1; next }
    fenced == "yes" && /^```/ { inside = 0; next }
    fenced == "yes" && !inside { next }
    {
      line = $0
      if (incomment) {
        if (index(line, "*/") == 0) next
        line = substr(line, index(line, "*/") + 2)
        incomment = 0
      }
      while (index(line, "/*") > 0) {
        start = index(line, "/*")
        rest = substr(line, start + 2)
        if (index(rest, "*/") == 0) { line = substr(line, 1, start - 1); incomment = 1; break }
        line = substr(line, 1, start - 1) substr(rest, index(rest, "*/") + 2)
      }
      if (index(line, "{") > 0) {
        sel = substr(line, 1, index(line, "{") - 1)
        gsub(/^[[:space:]]+|[[:space:]]+$/, "", sel)
        depth++
        stack[depth] = sel
        next
      }
      if (line ~ /^[[:space:]]*--[A-Za-z0-9-]+:/) {
        decl = line
        gsub(/^[[:space:]]+|;[[:space:]]*$/, "", decl)
        name = substr(decl, 1, index(decl, ":") - 1)
        value = substr(decl, index(decl, ":") + 1)
        gsub(/^[[:space:]]+|[[:space:]]+$/, "", value)
        ctx = stack[1]
        for (i = 2; i <= depth; i++) ctx = ctx " > " stack[i]
        print ctx "|" name "|" value
      }
      if (index(line, "}") > 0) depth--
    }
  ' "$1"
}

# Covers: TOOL-08
test_ui_taste_skill_tokens_match_web_tokens() {
  [[ -f "$skill" ]] || fail "missing $skill"
  local web skill_tokens
  web="$(custom_properties "$tokens" no | sort)"
  skill_tokens="$(custom_properties "$skill" yes | sort)"
  # Both themes and the reduced-motion block are there, so the comparison is not empty.
  assert_contains "$web" ":root|--primary|"
  assert_contains "$web" ":root[data-theme='dark']|--primary|"
  assert_contains "$web" "@media (prefers-reduced-motion: reduce) > :root|--dur-fast|0ms"
  if [[ "$web" != "$skill_tokens" ]]; then
    fail "the skill's tokens differ from web/src/styles/tokens.css:" \
      "$(diff <(echo "$web") <(echo "$skill_tokens") || true)"
  fi

  # The comparison sees a changed value: a copy of tokens.css with one value changed
  # no longer matches.
  new_temp_dir
  sed 's/--dur-base: 200ms;/--dur-base: 250ms;/' "$tokens" >"$TEST_TMP/tokens.css"
  [[ "$(custom_properties "$TEST_TMP/tokens.css" no | sort)" != "$skill_tokens" ]] ||
    fail "a changed token value went unnoticed"

  # The original skill's reference screenshots of third-party sites stay out of the repo.
  [[ -z "$(find "$(dirname "$skill")" -type f ! -name SKILL.md)" ]] ||
    fail "the skill directory holds files other than SKILL.md"
}
