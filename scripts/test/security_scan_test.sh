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
}

# Covers: NFR-SEC-07
test_trivy_scans_every_image_compose_runs() {
  check_scan_setup "$compose_file" "$makefile"
  # Every runtime image is one we build, so none escapes the apk upgrade or the scan.
  local svc image
  while IFS=$'\t' read -r svc image; do
    [[ "$image" == scc-*:local ]] || fail "service $svc runs a third-party image ($image) directly"
  done < <(runtime_images)

  # The check itself catches a service whose image is left out of the scan.
  new_temp_dir
  cp "$compose_file" "$TEST_TMP/compose.yaml"
  sed 's/^SCAN_IMAGES := .*/SCAN_IMAGES := scc-backend:local scc-web:local/' "$makefile" >"$TEST_TMP/Makefile"
  assert_status 1 check_scan_setup "$TEST_TMP/compose.yaml" "$TEST_TMP/Makefile"
  assert_contains "$OUTPUT" "scc-db:local, which make trivy does not scan"
}

# check_ignores file: fails unless every entry has an id, at least one path, a statement
# and an expired_at date.
check_ignores() {
  awk '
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
      if (n == 0) problems = problems "no entries under vulnerabilities\n"
      printf "%s", problems
      exit problems != ""
    }
  ' "$1"
}

# Covers: NFR-SEC-07
test_trivy_ignores_have_a_path_a_reason_and_an_expiry() {
  [[ -f "$ignore_file" ]] || fail "missing $ignore_file"
  assert_status 0 check_ignores "$ignore_file"

  # The check catches an entry without a path, a reason or an expiry.
  new_temp_dir
  local mutation
  for mutation in '/^      - usr\/local\/bin\/gosu$/d' '/^      .* is not linked/d' '/^    expired_at:/d'; do
    awk 'BEGIN { n = 0 } /^  - id:/ { n++ } n <= 1 { print }' "$ignore_file" | sed -E "$mutation" >"$TEST_TMP/ignore.yaml"
    assert_status 1 check_ignores "$TEST_TMP/ignore.yaml"
  done
}
