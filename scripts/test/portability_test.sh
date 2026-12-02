# Tests that a clone works the same on Windows, macOS and Linux (NFR-OPS-08).
# shellcheck shell=bash

# Git for Windows clones with core.autocrlf=true unless told otherwise. This builds a
# small repository with the repo's own .gitattributes and the kinds of file that broke
# (a .sh script, a script without an extension, a Markdown file, an SQL file, a PNG
# whose bytes hold "\r\n"), clones it as Windows would, and checks that no text file
# gained a CR and the PNG is byte for byte the same. The same clone without the
# .gitattributes gains CRs, so the check is not passing for nothing.
# Covers: NFR-OPS-08
test_gitattributes_keeps_lf_in_a_windows_style_clone() {
  new_temp_dir
  local src="$TEST_TMP/src" texts=(run.sh scripts/trace-check README.md sql/0001_init.sql)
  make_repo() { # dir with_attributes
    mkdir -p "$1/scripts" "$1/sql"
    printf '#!/usr/bin/env bash\necho ok\n' >"$1/run.sh"
    printf '#!/usr/bin/env bash\necho ok\n' >"$1/scripts/trace-check"
    printf '# Title\n\nText.\n' >"$1/README.md"
    printf 'CREATE TABLE t (id int);\n' >"$1/sql/0001_init.sql"
    printf '\x89PNG\r\n\x1a\n\x00\x01' >"$1/image.png"
    if [[ "$2" == yes ]]; then cp "$REPO_ROOT/.gitattributes" "$1/"; fi
    git -C "$1" init -q
    git -C "$1" add -A
    git -C "$1" -c user.name=test -c user.email=test@example.invalid commit -q -m init
  }
  local f
  make_repo "$src" yes
  git -c core.autocrlf=true clone -q "$src" "$TEST_TMP/windows"
  for f in "${texts[@]}"; do
    if grep -q $'\r' "$TEST_TMP/windows/$f"; then
      fail "$f was checked out with CRLF under core.autocrlf=true"
    fi
  done
  cmp -s "$src/image.png" "$TEST_TMP/windows/image.png" || fail "the PNG changed in the clone"
  assert_status 0 bash "$TEST_TMP/windows/run.sh"
  assert_eq ok "$OUTPUT" "the cloned script does not run"

  # The control: without the attributes, the same clone writes CRLF.
  make_repo "$TEST_TMP/plain" no
  git -c core.autocrlf=true clone -q "$TEST_TMP/plain" "$TEST_TMP/plain-windows"
  grep -q $'\r' "$TEST_TMP/plain-windows/run.sh" ||
    fail "without .gitattributes the clone has no CRLF either, so the check proves nothing"
}

# Every tracked file is stored with LF and is either text checked out with LF or
# binary: no file falls outside the rule above.
# Covers: NFR-OPS-08
test_every_tracked_file_is_lf_text_or_binary() {
  local listing bad
  listing="$(git -C "$REPO_ROOT" ls-files --eol)"
  [[ -n "$listing" ]] || fail "git ls-files listed nothing"
  bad="$(awk -F'\t' '{
      split($1, col, " +")
      index_eol = col[1]; attr = substr($1, index($1, "attr/") + 5)
      sub(/ +$/, "", attr)
      text = (attr == "text=auto eol=lf" && (index_eol == "i/lf" || index_eol == "i/none"))
      binary = (attr == "-text" && index_eol == "i/-text")
      if (!text && !binary) print
    }' <<<"$listing")"
  [[ -z "$bad" ]] || fail "files outside the line-ending rule:" "$bad"
}

# Paths that one system takes and another refuses: two names that differ only in case
# (one file on macOS and Windows), a character or a name Windows refuses, a symlink
# (a plain file on Windows without symlink support), a path long enough to meet
# Windows' 260-character limit inside a deep folder, and a script that lost its
# executable bit.
# Covers: NFR-OPS-08
test_paths_work_on_windows_macos_and_linux() {
  local files
  files="$(git -C "$REPO_ROOT" ls-files)"
  assert_eq "" "$(sort -f <<<"$files" | uniq -di)" "paths that differ only in case"
  assert_eq "" "$(grep -E '[:*?"<>|\\]|[. ]$|[. ]/' <<<"$files")" "paths with a character Windows refuses"
  # Windows reserves these names in any case and with any extension ("aux.go").
  assert_eq "" "$(grep -iE '(^|/)(con|prn|aux|nul|com[0-9]|lpt[0-9])(\.[^/]*)?(/|$)' <<<"$files")" \
    "paths with a name Windows reserves"
  assert_eq "" "$(git -C "$REPO_ROOT" ls-files -s | awk '$1 == "120000" { print $4 }')" "symlinks"
  assert_eq "" "$(awk 'length($0) > 150' <<<"$files")" "paths over 150 characters"
  local path mode not_executable=""
  while IFS=$'\t' read -r mode path; do
    if [[ "$(head -c 2 "$REPO_ROOT/$path")" == '#!' && "${mode%% *}" != 100755 ]]; then
      not_executable+="$path"$'\n'
    fi
  done < <(git -C "$REPO_ROOT" ls-files -s | awk '{ print $1 "\t" $4 }')
  assert_eq "" "$not_executable" "scripts without the executable bit"
}

# macOS ships GNU make 3.81. The Makefile uses nothing newer, except .SHELLFLAGS (3.82),
# which 3.81 ignores: there a recipe runs with plain `bash -c`, so each recipe of several
# commands stops on a failure by itself (&&, `|| exit 1`, an explicit exit). Only the
# lines outside recipes are read, since a recipe's shell code may hold "!=" and the like.
# Covers: NFR-OPS-08
test_makefile_needs_no_make_newer_than_macos_ships() {
  local directives
  directives="$(grep -v -e $'^\t' -e '^[[:space:]]*#' "$REPO_ROOT/Makefile")"
  [[ "$directives" == *"SHELL := bash"* ]] || fail "the Makefile was not read"
  local found
  found="$(grep -nE '^\.(ONESHELL|RECIPEPREFIX|NOTINTERMEDIATE|EXTRA_PREREQS|WAIT)\b|^(undefine|private) |!=|::=|&:|\$\((file|guile|let|intcmp) |\.SHELLSTATUS' <<<"$directives" || true)"
  assert_eq "" "$found" "make features newer than GNU make 3.81"
}
