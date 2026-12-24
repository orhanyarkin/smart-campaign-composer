# Smart Campaign Composer: security rules

## Threat model
A marketer submits a free-text campaign brief. Claude turns it into a segment rule and
SMS/email copy. The backend queries a user table that holds PII (name, email, phone,
channel consents) and sends messages through a queue to a provider. The brief and every
LLM response are attacker-controlled: prompt injection in the brief can make the model
return anything. Treat them as untrusted input everywhere.

## Untrusted input: brief and LLM output
- LLM output is parsed as JSON and validated against a strict schema in the backend
  before use. Unknown fields, unknown enum values and out-of-range values are rejected,
  not coerced.
- Flag any path where the brief or LLM output reaches SQL, a shell, a file path, an
  outbound URL, a template engine or a log without validation.
- Flag any redirect target or fetched URL taken from the brief, the LLM or the request
  (query, body or headers). Redirect targets come only from server-side data built from
  config (NFR-SEC-05).

## SQL
- Segment rules become SQL only through a whitelist of fields and operators defined in
  code. Column names and operators come from that whitelist; values are always bound
  parameters.
- Flag string concatenation or `fmt.Sprintf` into SQL, raw SQL text taken from the LLM
  or the client, and identifiers that are not looked up in the whitelist.
- The SQL text handed to pgx is constant (NFR-SEC-06, D-13). Only three functions may
  pass other SQL: the segment compiler's `CountAudience` and `FreezeAudience` (compiled
  rules) and the migration runner's `applyOne` (embedded files). Only the test helper
  (`internal/store/pgtest`) may concatenate a name Postgres cannot bind, its database
  name, quoted with a direct `pgx.Identifier{...}.Sanitize()` call. Flag anything else.

## Consent and audience boundaries
- Channel consent and audience boundaries are enforced in backend code, never by the
  prompt or the frontend. Consent is checked in the audience query and again at send
  time.
- Flag a send path that skips the consent check, trusts a recipient list or audience
  size supplied by the client or the LLM, or lets the LLM widen the audience beyond the
  validated rule.

## LLM content in the frontend
- LLM-generated text or HTML is never rendered unsanitized. Flag `v-html`, `innerHTML`,
  `insertAdjacentHTML` or similar on LLM or user content unless it passes through an
  allowlist-based sanitizer first. Plain text interpolation is the default.

## PII in logs
- Phone numbers, email addresses and names are never logged: not in app logs, error
  messages, queue payload dumps, metric labels, or LLM prompt/response logs. Log user
  IDs instead.
- Flag logging of whole user records, rendered messages (they contain names through
  `{{first_name}}`), and provider request bodies.
- An unsubscribe token unsubscribes its holder: the api logs the route pattern, and
  nginx logs `/api/unsubscribe/{token}` (FR-CNT-15). Flag a log line with the raw path.
- The stored provider request (`deliveries.payload`) holds the recipient's address and
  name: it goes only to the provider. Flag it in a log, an error or an API answer.

## Send path
- Every attempt re-reads consent right before the provider call and carries the
  delivery's idempotency key with the payload stored at its first attempt; flag a
  retry that renders again or a send without the key (FR-SND-03, FR-SND-04).
- The mock's `/control/script` stays off unless `MOCK_CONTROL_ENABLED=true`, which
  production refuses (FR-MCK-04).

## Secrets
- A secret is a credential for anything reachable from outside the local compose
  network: `ANTHROPIC_API_KEY`, tokens, and any real database password. Secrets come
  only from environment variables. No hardcoded value or fallback in code, tests,
  fixtures, Dockerfiles or compose files. `.env.example` holds placeholders only.
- One labelled exception (D-12): compose defaults `POSTGRES_PASSWORD` to the local
  development value `scc-local-dev-only`, because the database is not published. It
  is not a secret, and the app refuses it when `APP_ENV=production`. Flag any other
  default for a credential, and any path where this value could reach a real
  deployment.
- The only way to the database from the host is the opt-in `db-proxy` of the
  `devtools` profile, on 127.0.0.1 (NFR-SEC-04, D-28). Flag a published port on `db` or
  `test-db`, a published port that does not bind 127.0.0.1, a service on the host's
  network, and a devtools service that runs without its profile.
- Flag secrets passed as build args, baked into images, returned by an API, sent to
  the frontend, or written to logs.

## Supply chain
- Every image compose runs is scanned by Trivy in CI; an exception goes only into
  `.trivyignore.yaml` with a path, a reason and an expiry (NFR-SEC-07, D-15).
- Dependabot proposes monthly updates for every module, package, action and base image
  (NFR-SEC-08). It has no security updates for docker images: between two runs only Trivy
  in CI finds a vulnerable one, among the images we run (D-15). Flag a new `go.mod`,
  `package.json` or Dockerfile directory without an update entry, and a GitHub Action not
  pinned by SHA (DEL-07).
