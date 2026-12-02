# Tests for compose.yaml.
# shellcheck shell=bash

compose="$REPO_ROOT/compose.yaml"

# service_block prints the lines of one service, from "  name:" to the next service.
service_block() {
  awk -v svc="$1" '
    /^services:/ { in_services = 1; next }
    in_services && /^[^ #]/ { in_services = 0 }
    in_services && /^  [A-Za-z0-9_-]+:/ { current = $1; sub(/:$/, "", current) }
    in_services && current == svc { print }
  ' "$compose"
}

# Covers: NFR-TST-01
test_compose_test_profile_forces_mock_llm_without_key() {
  local tools
  tools="$(service_block tools)"
  [[ -n "$tools" ]] || fail "compose.yaml has no tools service"
  assert_contains "$tools" "profiles: [test]"
  # Literal values, not ${...}: the host environment and .env cannot reach the tests.
  assert_contains "$tools" 'ANTHROPIC_API_KEY: ""'
  assert_contains "$tools" "LLM_PROVIDER: mock"
  assert_contains "$tools" "APP_ENV: test"
  if grep -E '^\s+(ANTHROPIC_API_KEY|LLM_PROVIDER):.*\$\{' <<<"$tools"; then
    fail "the test profile must not take the LLM settings from the environment"
  fi
  # The repo is mounted read-only, so no test can change it.
  assert_contains "$tools" "- .:/src:ro"
}

# published_ports prints "service<TAB>entry" for every entry of a service's ports list.
published_ports() {
  awk '
    /^services:/ { in_services = 1; next }
    in_services && /^[^ #]/ { in_services = 0 }
    in_services && /^  [A-Za-z0-9_-]+:/ { svc = $1; sub(/:$/, "", svc); in_ports = 0; next }
    in_services && /^    ports:/ { in_ports = 1; next }
    in_ports && /^      - / { entry = $0; sub(/^      - /, "", entry); print svc "\t" entry; next }
    in_ports && /^    [^ ]/ { in_ports = 0 }
  ' "${1:-$compose}"
}

# check_published_ports file: fails unless every port compose publishes binds
# 127.0.0.1, no service shares the host's network, and no database service publishes a
# port (only db-proxy, behind its profile, reaches the database from the host).
check_published_ports() {
  local file="$1" svc entry n=0
  while IFS=$'\t' read -r svc entry; do
    n=$((n + 1))
    [[ "$entry" =~ ^\"127\.0\.0\.1: ]] || fail "service $svc publishes $entry on more than 127.0.0.1"
    [[ "$svc" != db && "$svc" != test-db ]] || fail "service $svc publishes the database ($entry)"
  done < <(published_ports "$file")
  ((n > 0)) || fail "no published port found in $file, so nothing was checked"
  if grep -qE '^\s+network_mode:\s*"?host' "$file"; then
    fail "a service shares the host's network, which bypasses the port rules"
  fi
  # Ports are read only as a block list right under a service. Any other form, such as
  # a flow list or a list in an x- anchor, would escape the check, so it fails.
  local stray
  stray="$(awk '
    /^services:/ { in_services = 1; next }
    /^[^ #]/ { in_services = 0 }
    /^[ \t]*ports:/ && (!in_services || $0 !~ /^    ports:[ \t]*$/) { print NR ": " $0 }
  ' "$file")"
  [[ -z "$stray" ]] || fail "ports written where this check cannot read them: $stray"
}

# Covers: NFR-OPS-07, NFR-SEC-04
test_compose_publishes_only_on_localhost_and_never_the_database() {
  check_published_ports "$compose"
  # The two tools are among the ports checked, on their documented defaults.
  local ports
  ports="$(published_ports)"
  assert_contains "$ports" $'api-docs\t"127.0.0.1:${API_DOCS_PORT:-8088}:8080"'
  assert_contains "$ports" $'db-proxy\t"127.0.0.1:${DB_PROXY_PORT:-5433}:5432"'

  # The check catches a published database, a port on every interface, and the host's
  # network.
  new_temp_dir
  sed 's|^  db:$|  db:\n    ports:\n      - "127.0.0.1:5432:5432"|' "$compose" >"$TEST_TMP/compose.yaml"
  assert_status 1 check_published_ports "$TEST_TMP/compose.yaml"
  assert_contains "$OUTPUT" "service db publishes the database"
  # shellcheck disable=SC2016 # the literal ${...} of compose.yaml is what is replaced
  sed 's|"127.0.0.1:${DB_PROXY_PORT:-5433}:5432"|"${DB_PROXY_PORT:-5433}:5432"|' "$compose" >"$TEST_TMP/compose.yaml"
  assert_status 1 check_published_ports "$TEST_TMP/compose.yaml"
  assert_contains "$OUTPUT" "service db-proxy publishes"
  sed 's|^  worker:$|  worker:\n    network_mode: host|' "$compose" >"$TEST_TMP/compose.yaml"
  assert_status 1 check_published_ports "$TEST_TMP/compose.yaml"
  assert_contains "$OUTPUT" "shares the host's network"
  # It also refuses the forms it cannot read: a flow list, and ports in an anchor.
  sed 's|^  worker:$|  worker:\n    ports: ["0.0.0.0:9999:9999"]|' "$compose" >"$TEST_TMP/compose.yaml"
  assert_status 1 check_published_ports "$TEST_TMP/compose.yaml"
  assert_contains "$OUTPUT" "ports written where this check cannot read them"
  sed 's|^x-devtools: &devtools$|x-devtools: \&devtools\n  ports:\n    - "0.0.0.0:9999:9999"|' "$compose" >"$TEST_TMP/compose.yaml"
  assert_status 1 check_published_ports "$TEST_TMP/compose.yaml"
  assert_contains "$OUTPUT" "ports written where this check cannot read them"
}

# proxied_locations conf: prints "kind<TAB>match<TAB>proxied" for every location of an
# nginx configuration: kind is exact, regex or prefix, and proxied is 1 when the
# location passes the request on (proxy_pass).
proxied_locations() {
  awk '
    /^[ \t]*location / {
      kind = "prefix"; match_text = $2
      if ($2 == "=") { kind = "exact"; match_text = $3 }
      if ($2 == "~") { kind = "regex"; match_text = $3 }
      proxied = 0; inside = 1; next
    }
    inside && /proxy_pass/ { proxied = 1 }
    inside && /^[ \t]*}/ { print kind "\t" match_text "\t" proxied; inside = 0 }
  ' "$1"
}

# check_proxy_covers_document conf doc: fails unless every path of the document reaches
# a location of conf that passes it to the api, and none is caught by a location that
# answers by itself.
check_proxy_covers_document() {
  local conf="$1" doc="$2" path kind match_text proxied n=0 hit
  while read -r path; do
    n=$((n + 1))
    hit=""
    while IFS=$'\t' read -r kind match_text proxied; do
      case "$kind" in
      exact) [[ "$path" == "$match_text" ]] || continue ;;
      regex) [[ "$path" =~ $match_text ]] || continue ;;
      prefix) [[ "$path" == "$match_text"* ]] || continue ;;
      esac
      if [[ "$proxied" != 1 ]]; then
        fail "$path is answered by location $match_text, not passed to the api"
      fi
      hit=1
    done < <(proxied_locations "$conf")
    [[ -n "$hit" ]] || fail "$path of the document matches no location that passes it to the api"
  done < <(sed -n 's|^  \(/[^:]*\):$|\1|p' "$doc")
  ((n > 0)) || fail "no path found in $doc, so nothing was checked"
}

# Covers: NFR-OPS-07
# Swagger UI's "Try it out" reaches every route of the document through its own
# origin, so a new route cannot be left out of the proxy.
test_api_docs_proxy_sends_every_path_of_the_document_to_the_api() {
  local conf="$REPO_ROOT/tools/devtools/api-docs.conf" doc="$REPO_ROOT/backend/api/openapi.yaml"
  check_proxy_covers_document "$conf" "$doc"
  assert_contains "$(proxied_locations "$conf")" $'prefix\t/api/\t1'

  # The check catches a path that no location passes on.
  new_temp_dir
  sed 's|location /r/ {|location /redirects/ {|' "$conf" >"$TEST_TMP/api-docs.conf"
  assert_status 1 check_proxy_covers_document "$TEST_TMP/api-docs.conf" "$doc"
  assert_contains "$OUTPUT" "/r/{code} of the document matches no location"
}

# anchor_block name: the lines of a top-level `x-name: &name` block.
anchor_block() {
  awk -v name="x-$1:" '$1 == name { on = 1; next } on && /^[^ #]/ { exit } on { print }' "$compose"
}

# Covers: NFR-OPS-07, NFR-SEC-04
test_compose_dev_tools_start_only_behind_their_profile() {
  local tools svc block
  tools="$(anchor_block devtools)"
  [[ -n "$tools" ]] || fail "compose.yaml has no x-devtools anchor"
  assert_contains "$tools" "profiles: [devtools]"
  assert_contains "$tools" "image: scc-devtools:local"
  assert_contains "$tools" "read_only: true"
  assert_contains "$tools" "cap_drop: [ALL]"
  for svc in api-docs db-proxy; do
    block="$(service_block "$svc")"
    [[ -n "$block" ]] || fail "compose.yaml has no $svc service"
    assert_contains "$block" "<<: *devtools"
    assert_not_contains "$block" "profiles:" "$svc must keep the anchor's devtools profile"
  done
  # Only the two tools take the anchor, so nothing else joins the profile by accident,
  # and no default service runs the tools' image.
  assert_eq 2 "$(grep -c '<<: \*devtools' "$compose")"
  # Swagger UI shows the file the Go tests check, read-only.
  assert_contains "$(service_block api-docs)" "- ./backend/api/openapi.yaml:/srv/spec/openapi.yaml:ro"
  # db-proxy forwards to the database service and nothing else.
  # shellcheck disable=SC2016 # the literal nginx variable is what is searched for
  assert_contains "$(<"$REPO_ROOT/tools/devtools/db-proxy.conf")" 'set $db_upstream db:5432;'
  # nginx runs as its own user, not root.
  grep -qxF "USER nginx" "$REPO_ROOT/tools/devtools/Dockerfile" || fail "tools/devtools/Dockerfile must run as nginx"
  # Swagger UI sends nothing off the machine: its validator badge, which posts the
  # document's address to validator.swagger.io, is off, and its page may load and call
  # only its own origin.
  assert_contains "$(<"$REPO_ROOT/tools/devtools/swagger-initializer.js")" "validatorUrl: null,"
  local csp
  csp="$(grep -o 'Content-Security-Policy "[^"]*"' "$REPO_ROOT/tools/devtools/api-docs.conf")"
  assert_contains "$csp" "default-src 'self';"
  assert_contains "$csp" "connect-src 'self';"
  assert_contains "$csp" "script-src 'self';"
  assert_not_contains "$csp" "http" "the page's CSP must name no other origin"
}
