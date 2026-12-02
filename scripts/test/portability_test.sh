# Tests that a clone works the same on Windows, macOS and Linux (NFR-OPS-08).
# shellcheck shell=bash

# Git for Windows clones with core.autocrlf=true unless told otherwise. This builds a
# small repository with the repo's own .gitattributes and the kinds of file that broke
# (a .sh script, a script without an extension, a Markdown file, an SQL file), and a
# PNG-like file whose bytes hold "\r\n" but no NUL or control byte, so git would take it
# for text without the "*.png binary" line (a real PNG's NUL and \x1a make git guess
# binary anyway). It clones it as Windows would, and checks that no text file gained a
# CR and the PNG is byte for byte the same. The same clone without the .gitattributes
# gains CRs, so the check is not passing for nothing.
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
    printf '\x89PNG\r\nIHDR\r\n' >"$1/image.png"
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

# outside_eol_rule reads `git ls-files --eol` and prints each file that is neither text
# stored and checked out with LF nor binary.
outside_eol_rule() {
  awk -F'\t' '{
    split($1, col, " +")
    index_eol = col[1]; attr = substr($1, index($1, "attr/") + 5)
    sub(/ +$/, "", attr)
    text = (attr == "text=auto eol=lf" && (index_eol == "i/lf" || index_eol == "i/none"))
    binary = (attr == "-text" && index_eol == "i/-text")
    if (!text && !binary) print $2
  }'
}

# Every tracked file is stored with LF and is either text checked out with LF or
# binary: no file falls outside the rule above. The rule is tried first on a listing
# with one file of each kind it must refuse.
# Covers: NFR-OPS-08
test_every_tracked_file_is_lf_text_or_binary() {
  local sample
  sample="$(printf '%s\t%s\n' \
    'i/lf    w/lf    attr/text=auto eol=lf ' good.sh \
    'i/-text w/-text attr/-text            ' good.png \
    'i/crlf  w/crlf  attr/text=auto eol=lf ' stored-crlf.sh \
    'i/lf    w/lf    attr/                 ' no-rule.sh \
    'i/-text w/-text attr/text=auto eol=lf ' binary-as-text.png)"
  assert_eq $'stored-crlf.sh\nno-rule.sh\nbinary-as-text.png' "$(outside_eol_rule <<<"$sample")" \
    "the rule on its sample"

  local listing
  listing="$(git -C "$REPO_ROOT" ls-files --eol)"
  [[ -n "$listing" ]] || fail "git ls-files listed nothing"
  assert_eq "" "$(outside_eol_rule <<<"$listing")" "files outside the line-ending rule"
}

# unportable_paths reads paths, one a line, and prints each one that some system
# refuses, with why: two names that differ only in case, as files or as folders (one
# entry on macOS and Windows); a character or a name Windows refuses, in any case and
# with any extension ("aux.go"); a path long enough to meet Windows' 260-character
# limit inside a deep folder.
unportable_paths() {
  local paths
  paths="$(cat)"
  { awk -F/ '{ p = ""; for (i = 1; i <= NF; i++) { p = (i == 1 ? $1 : p "/" $i); print p } }' <<<"$paths" |
    LC_ALL=C sort -u | LC_ALL=C sort -f | uniq -Di | sed 's/^/case: /'; } || true
  grep -E '[:*?"<>|\\]|[. ]$|[. ]/' <<<"$paths" | sed 's/^/character: /' || true
  grep -iE '(^|/)(con|prn|aux|nul|com[0-9]|lpt[0-9])(\.[^/]*)?(/|$)' <<<"$paths" | sed 's/^/reserved: /' || true
  awk 'length($0) > 150 { print "long: " $0 }' <<<"$paths"
}

# Paths that one system takes and another refuses (above), a symlink (a plain file on
# Windows without symlink support), and a script that lost its executable bit. The
# path check is tried first on a sample with one path of each kind.
# Covers: NFR-OPS-08
test_paths_work_on_windows_macos_and_linux() {
  local long
  long="a/$(printf 'x%.0s' {1..150})"
  local sample
  sample="$(printf '%s\n' web/src/App.vue Docs/a.md docs/b.md 'a:b.txt' 'trailing.' \
    backend/internal/aux.go "$long")"
  assert_eq "$(printf '%s\n' 'case: Docs' 'case: docs' 'character: a:b.txt' \
    'character: trailing.' 'reserved: backend/internal/aux.go' "long: $long")" \
    "$(unportable_paths <<<"$sample")" "the path check on its sample"

  assert_eq "" "$(git -C "$REPO_ROOT" ls-files | unportable_paths)" "unportable paths"
  assert_eq "" "$(git -C "$REPO_ROOT" ls-files -s | awk '$1 == "120000" { print $4 }')" "symlinks"
  local path mode not_executable=""
  while IFS=$'\t' read -r mode path; do
    if [[ "$(head -c 2 "$REPO_ROOT/$path")" == '#!' && "${mode%% *}" != 100755 ]]; then
      not_executable+="$path"$'\n'
    fi
  done < <(git -C "$REPO_ROOT" ls-files -s | awk '{ print $1 "\t" $4 }')
  assert_eq "" "$not_executable" "scripts without the executable bit"
}

# newer_make_features reads a Makefile and prints each use of a feature newer than GNU
# make 3.81, except .SHELLFLAGS (3.82), which 3.81 ignores. Directives and "!=" are
# looked for outside recipes only, since a recipe's shell code may hold "!=". Make's own
# functions ($(file …), $(let …) and the like) are looked for in recipes too, where
# make expands them before the shell runs; "$$(" is the shell's and is skipped.
newer_make_features() {
  local makefile
  makefile="$(cat)"
  grep -nE '(^|[^$])\$\((file|guile|let|intcmp) |\$\(\.SHELLSTATUS\)' <<<"$makefile" || true
  grep -v -e $'^\t' -e '^[[:space:]]*#' <<<"$makefile" |
    grep -nE '^\.(ONESHELL|RECIPEPREFIX|NOTINTERMEDIATE|EXTRA_PREREQS|WAIT)\b|^(undefine|private) |!=|::=|&:' ||
    true
}

# macOS has long carried GNU make 3.81 (assumption, NFR-OPS-08). On it, a recipe runs
# with plain `bash -c`, without .SHELLFLAGS' -e, so each recipe of several commands
# stops on a failure by itself (&&, `|| exit 1`, an explicit exit). The scan is tried
# first on a sample with one feature of each kind and the shell forms it must pass.
# Covers: NFR-OPS-08
test_makefile_needs_no_make_newer_than_macos_ships() {
  local sample
  sample="$(printf '%s\n' 'X != date' '.ONESHELL:' 'a:' $'\t@echo $(file >out,x)' \
    $'\t@[ "$$a" != b ] && echo "$$(let x)"')"
  local found
  found="$(newer_make_features <<<"$sample" | sed 's/^[0-9]*://' | LC_ALL=C sort)"
  assert_eq $'\t@echo $(file >out,x)\n.ONESHELL:\nX != date' "$found" "the scan on its sample"

  [[ "$(cat "$REPO_ROOT/Makefile")" == *"SHELL := bash"* ]] || fail "the Makefile was not read"
  assert_eq "" "$(newer_make_features <"$REPO_ROOT/Makefile")" \
    "make features newer than GNU make 3.81"
}
