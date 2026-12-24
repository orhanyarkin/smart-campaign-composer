# Tests for the image scan: what Trivy scans, how it fails, and the ignore file.
# shellcheck shell=bash

makefile="$REPO_ROOT/Makefile"
compose_file="$REPO_ROOT/compose.yaml"
ignore_file="$REPO_ROOT/.trivyignore.yaml"

# runtime_images prints the image of every compose service outside the test profile.
# A service may take its image from an anchor (`x-backend: &backend` ... `<<: *backend`).
runtime_images() {
  awk '
    function flush() { if (svc != "" && !test_profile) print svc "\t" image }
    # Top-level anchors and the image each one sets.
    /^x-[A-Za-z0-9_-]+: &[A-Za-z0-9_-]+/ { anchor = $2; sub(/^&/, "", anchor); next }
    anchor != "" && /^  image:/ { anchor_image[anchor] = $2; next }
    /^[^ #]/ { anchor = "" }
    /^services:/ { in_services = 1; next }
    in_services && /^[^ #]/ { flush(); in_services = 0; svc = "" }
    in_services && /^  [A-Za-z0-9_-]+:/ { flush(); svc = $1; sub(/:$/, "", svc); image = ""; test_profile = 0; next }
    in_services && /^    <<: \*/ { ref = $2; sub(/^\*/, "", ref); if (image == "" && ref in anchor_image) image = anchor_image[ref] }
    in_services && /^    image:/ { image = $2 }
    in_services && /^    profiles:.*test/ { test_profile = 1 }
    END { if (in_services) flush() }
  ' "${1:-$compose_file}"
}

# make_value name: the value of a simple `NAME := value` line in the Makefile.
make_value() {
  sed -n "s/^$1 := //p" "${2:-$makefile}"
}

# trivy_recipe prints the recipe lines of the trivy target.
trivy_recipe() {
  awk '/^trivy:/ { on = 1; next } on && /^\t/ { print; next } on { exit }' "${1:-$makefile}"
}

# check_scan_setup compose_file makefile: fails unless every runtime image is scanned,
# strictly, by the pinned Trivy, which gets no Docker socket.
check_scan_setup() {
  local compose="$1" mk="$2" scan recipe svc image
  scan=" $(make_value SCAN_IMAGES "$mk") "
  while IFS=$'\t' read -r svc image; do
    [[ -n "$image" ]] || fail "service $svc has no image: name, so it cannot be scanned by name"
    [[ "$scan" == *" $image "* ]] || fail "service $svc runs $image, which make trivy does not scan"
  done < <(runtime_images "$compose")
  grep -qE "^FROM aquasec/trivy:[0-9.]+@sha256:[0-9a-f]{64}$" "$REPO_ROOT/tools/trivy/Dockerfile" ||
    fail "tools/trivy/Dockerfile must pin Trivy by digest"
  recipe="$(trivy_recipe "$mk")"
  assert_contains "$recipe" "--severity HIGH,CRITICAL"
  assert_contains "$recipe" "--exit-code 1"
  assert_contains "$recipe" "--ignorefile /config/.trivyignore.yaml"
  assert_not_contains "$recipe" "docker.sock" "the scanner must not get the Docker socket"
  assert_not_contains "$(<"$compose")" "docker.sock" "no compose service may mount the Docker socket"
  # Trivy reads the saved images from a read-only mount.
  [[ "$recipe" =~ -v\ \"[^\"]*:/scan:ro\" ]] || fail "the image tar files must be mounted read-only (:ro)"
}

# last_stage dockerfile: prints the lines of its final stage.
last_stage() {
  awk '/^FROM / { last = "" } { last = last $0 "\n" } END { printf "%s", last }' "$1"
}

# check_gosu dockerfile: fails unless gosu's source is a release's archive, pinned by
# checksum, and the final stage puts the gosu built from it over upstream's (D-15).
check_gosu() {
  grep -A1 -E '^ADD --checksum=sha256:[0-9a-f]{64} \\$' "$1" |
    grep -qE '^    https://github\.com/tianon/gosu/archive/refs/tags/[0-9.]+\.tar\.gz ' ||
    fail "gosu's source must be a release tag's archive, pinned by checksum"
  last_stage "$1" | grep -qxF 'COPY --from=gosu /out/gosu /usr/local/bin/gosu' ||
    fail "the final stage must replace upstream's gosu with the built one"
}

# Covers: NFR-SEC-07, NFR-OPS-07
test_trivy_scans_every_image_compose_runs() {
  check_scan_setup "$compose_file" "$makefile"
  # Every runtime image is one we build, so none escapes the apk upgrade or the scan.
  local svc image
  while IFS=$'\t' read -r svc image; do
    [[ "$image" == scc-*:local ]] || fail "service $svc runs a third-party image ($image) directly"
  done < <(runtime_images)
  # The Alpine-based images take the fixed packages at build time, in their last stage.
  local dockerfile
  for dockerfile in web/Dockerfile db/Dockerfile tools/devtools/Dockerfile; do
    last_stage "$REPO_ROOT/$dockerfile" | grep -qxF 'RUN apk upgrade --no-cache' ||
      fail "$dockerfile must run apk upgrade in its final stage"
  done
  check_gosu "$REPO_ROOT/db/Dockerfile"
  # The devtools image copies Swagger UI's files out of its image, pinned by digest
  # (D-28); that image itself is never run.
  grep -qE "^FROM swaggerapi/swagger-ui:v[0-9.]+@sha256:[0-9a-f]{64} AS swagger-ui$" "$REPO_ROOT/tools/devtools/Dockerfile" ||
    fail "tools/devtools/Dockerfile must pin Swagger UI by digest"
  # ... and runs on the web image's nginx, so both take the same fixes (D-28).
  local web_nginx
  web_nginx="$(grep -E '^FROM nginx:' "$REPO_ROOT/web/Dockerfile")"
  [[ -n "$web_nginx" ]] || fail "web/Dockerfile has no nginx stage"
  assert_eq "$web_nginx" "$(grep -E '^FROM nginx:' "$REPO_ROOT/tools/devtools/Dockerfile")" \
    "tools/devtools/Dockerfile must use the web image's nginx tag"

  # The checks themselves catch a built gosu that is not used, a gosu source without its
  # checksum, a service whose image is left out of the scan, and a writable mount.
  new_temp_dir
  grep -v '^COPY --from=gosu ' "$REPO_ROOT/db/Dockerfile" >"$TEST_TMP/Dockerfile"
  assert_status 1 check_gosu "$TEST_TMP/Dockerfile"
  assert_contains "$OUTPUT" "must replace upstream's gosu"
  sed 's/^ADD --checksum=sha256:[0-9a-f]* /ADD /' "$REPO_ROOT/db/Dockerfile" >"$TEST_TMP/Dockerfile"
  assert_status 1 check_gosu "$TEST_TMP/Dockerfile"
  assert_contains "$OUTPUT" "pinned by checksum"
  cp "$compose_file" "$TEST_TMP/compose.yaml"
  sed 's/^SCAN_IMAGES := .*/SCAN_IMAGES := scc-backend:local scc-web:local/' "$makefile" >"$TEST_TMP/Makefile"
  assert_status 1 check_scan_setup "$TEST_TMP/compose.yaml" "$TEST_TMP/Makefile"
  assert_contains "$OUTPUT" "scc-db:local, which make trivy does not scan"
  sed 's|:/scan:ro"|:/scan"|' "$makefile" >"$TEST_TMP/Makefile"
  assert_status 1 check_scan_setup "$TEST_TMP/compose.yaml" "$TEST_TMP/Makefile"
  assert_contains "$OUTPUT" "mounted read-only"
}

# check_go_images root: fails unless the backend, the toolbox and the db image's gosu are
# built on the same golang tag, with its patch version, and no other Dockerfile uses
# another one.
check_go_images() {
  local root="$1" file tag want=""
  for file in backend/Dockerfile tools/Dockerfile db/Dockerfile; do
    grep -qE '^FROM golang:[0-9]+\.[0-9]+\.[0-9]+-[a-z]+( AS [a-z]+)?$' "$root/$file" ||
      fail "$file has no stage on a golang image with a full version"
  done
  while IFS=: read -r file _ tag; do
    tag="${tag%% *}"
    want="${want:-$tag}"
    [[ "$tag" == "$want" ]] || fail "$file builds on golang:$tag, another on golang:$want; they must match"
  done < <(cd "$root" && find . -name Dockerfile -not -path '*/node_modules/*' -exec grep -HE '^FROM golang:' {} + | sort)
}

# Covers: NFR-SEC-07
# govulncheck runs on the toolbox's Go and judges its standard library, so its answer
# holds for the backend's binaries only when both are built with the same Go. gosu is
# rebuilt to get that Go's fixes too.
test_go_images_use_one_golang_version() {
  check_go_images "$REPO_ROOT"

  # The check itself catches each of the three when it moves alone, and a floating tag.
  new_temp_dir
  local file dir
  for file in backend tools db; do
    for dir in backend tools db; do
      mkdir -p "$TEST_TMP/$dir"
      cp "$REPO_ROOT/$dir/Dockerfile" "$TEST_TMP/$dir/Dockerfile"
    done
    sed -i -E 's/^(FROM golang:[0-9]+\.[0-9]+)\.[0-9]+/\1.99/' "$TEST_TMP/$file/Dockerfile"
    assert_status 1 check_go_images "$TEST_TMP"
    assert_contains "$OUTPUT" "they must match"
    sed -i -E 's/^(FROM golang:[0-9]+\.[0-9]+)\.99/\1/' "$TEST_TMP/$file/Dockerfile"
    assert_status 1 check_go_images "$TEST_TMP"
    assert_contains "$OUTPUT" "$file/Dockerfile has no stage on a golang image with a full version"
  done
}

# gitleaks_recipe prints the recipe lines of the gitleaks target.
gitleaks_recipe() {
  awk '/^gitleaks:/ { on = 1; next } on && /^\t/ { print; next } on { exit }' "$makefile"
}

# Covers: NFR-SEC-04
test_gitleaks_tree_scan_skips_only_env_files() {
  local recipe config="$REPO_ROOT/tools/gitleaks-tree.toml"
  recipe="$(gitleaks_recipe)"
  assert_contains "$recipe" "gitleaks dir --no-banner --redact --config tools/gitleaks-tree.toml ."
  # The history scan keeps the default rules, so a committed env file still fails.
  assert_contains "$recipe" "gitleaks git --no-banner --redact ."
  assert_not_contains "$(grep 'gitleaks git' <<<"$recipe")" "--config"

  # The config skips the env files and nothing else. The tree is a git repo that
  # ignores them, as this repo's .gitignore does.
  new_temp_dir
  mkdir -p "$TEST_TMP/tree/sub"
  git -C "$TEST_TMP/tree" init -q
  printf '.env\n.env.*\n!.env.example\n' >"$TEST_TMP/tree/.gitignore"
  # A made-up GitHub token, put together at run time so this file holds none.
  local prefix="ghp" token
  token="${prefix}_aB3dE5fG7hJ9kL1mN3pQ5rS7tU9vW1xY3zA5"
  printf 'GITHUB_TOKEN=%s\n' "$token" >"$TEST_TMP/tree/.env"
  printf 'GITHUB_TOKEN=%s\n' "$token" >"$TEST_TMP/tree/sub/.env.local"
  # gitleaks dir scans files that git ignores, which is why the config is needed.
  assert_status 1 gitleaks dir --no-banner --redact "$TEST_TMP/tree"
  assert_status 0 gitleaks dir --no-banner --redact --config "$config" "$TEST_TMP/tree"
  # The tracked template is skipped too; the history scan covers what is committed.
  printf 'GITHUB_TOKEN=%s\n' "$token" >"$TEST_TMP/tree/.env.example"
  assert_status 0 gitleaks dir --no-banner --redact --config "$config" "$TEST_TMP/tree"
  printf 'token = "%s"\n' "$token" >"$TEST_TMP/tree/sub/app.txt"
  assert_status 1 gitleaks dir --no-banner --redact --config "$config" "$TEST_TMP/tree"
  assert_not_contains "$OUTPUT" "$token" "--redact must keep the token out of the report"
}

# check_ignores file: fails unless every entry has an id, at least one path, a statement
# and an expired_at date. A file without entries must say so with `vulnerabilities: []`,
# so a list that the check cannot read does not pass as an empty one.
check_ignores() {
  awk '
    /^vulnerabilities: \[\]$/ { empty = 1 }
    function check() {
      if (id == "") return
      if (!paths) problems = problems id ": no paths (an ignore must be limited to a path)\n"
      if (!statement) problems = problems id ": no statement (an ignore needs its reason)\n"
      if (expiry !~ /^[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]$/) problems = problems id ": no expired_at date\n"
    }
    /^  - id:/ { check(); id = $3; paths = 0; statement = 0; expiry = ""; in_paths = 0; in_statement = 0; n++; next }
    /^    paths:/ { in_paths = 1; in_statement = 0; next }
    /^    statement:/ {
      in_paths = 0; in_statement = 1
      rest = $0; sub(/^    statement:[ \t]*(>-|\|)?[ \t]*/, "", rest)
      if (rest != "") statement = 1
      next
    }
    /^    expired_at:/ { in_paths = 0; in_statement = 0; expiry = $2; next }
    in_paths && /^      - [^ ]/ { paths++; next }
    in_statement && /^      [^ ]/ { statement = 1; next }
    /^    [a-z_]+:/ { in_paths = 0; in_statement = 0 }
    END {
      check()
      if (n == 0 && !empty) problems = problems "no entries, and no `vulnerabilities: []` that says so\n"
      if (n > 0 && empty) problems = problems "`vulnerabilities: []` beside entries\n"
      printf "%s", problems
      exit problems != ""
    }
  ' "$1"
}

# Covers: NFR-SEC-07
test_trivy_ignores_have_a_path_a_reason_and_an_expiry() {
  [[ -f "$ignore_file" ]] || fail "missing $ignore_file"
  assert_status 0 check_ignores "$ignore_file"

  # The list may be empty, so the rules are tried on an entry of the test's own: the
  # check accepts it whole, and catches it without a path, a reason or an expiry.
  new_temp_dir
  local entry="$TEST_TMP/entry.yaml" mutation
  printf '%s\n' 'vulnerabilities:' '  - id: CVE-2026-00000' '    paths:' \
    '      - usr/local/bin/example' '    statement: >-' \
    '      HIGH in example: the package is not linked.' '    expired_at: 2027-01-31' >"$entry"
  assert_status 0 check_ignores "$entry"
  for mutation in '/^      - usr/d' '/^      HIGH/d' '/^    expired_at:/d'; do
    sed "$mutation" "$entry" >"$TEST_TMP/ignore.yaml"
    assert_status 1 check_ignores "$TEST_TMP/ignore.yaml"
    assert_contains "$OUTPUT" "CVE-2026-00000: no"
  done
  # ... and a list that lost its entries, or one marked empty that has some.
  echo 'vulnerabilities:' >"$TEST_TMP/ignore.yaml"
  assert_status 1 check_ignores "$TEST_TMP/ignore.yaml"
  sed 's/^vulnerabilities:$/vulnerabilities: []/' "$entry" >"$TEST_TMP/ignore.yaml"
  assert_status 1 check_ignores "$TEST_TMP/ignore.yaml"
}
