# Security

The long form of the README's [Security](../README.md#security) section. The threat
model and the rules are in `.claude/claude-security-guidance.md`; the requirements are
SPEC §7.3.

**Secrets.** They come only from the environment, and no secret has a default
(NFR-SEC-04). The one labelled default is the local database password (D-12), which the
app refuses when `APP_ENV=production`. The API key and the password show as
`[redacted]` in logs and never appear in responses.

**The database password is for local development only** (D-12). Compose defaults
`POSTGRES_PASSWORD` to `scc-local-dev-only`, and the app refuses to start with that
value when `APP_ENV=production`. Postgres takes the password only when its data volume
is first created: after changing it, run `docker compose down -v`, which also deletes
the local data. (The image's variables "only have an effect if you start the container
with a data directory that is empty": the postgres image documentation,
https://hub.docker.com/_/postgres, checked 2026-11-28.)

**Checks in CI** (the `security` job, and the `image-scan` job for Trivy; locally
`make security` runs them all but the session scrub, which is `scripts/scrub-sessions
--check`):

| Check | What fails it |
|---|---|
| gitleaks | A secret in the working tree (`ai-sessions/` included) or anywhere in the git history. The tree scan skips the local `.env` and `.env.*` files, `.env.example` included; the history scan covers every committed file. |
| `scripts/scrub-sessions --check` | An email address, a token or a go.sum hash (which gitleaks reads as an API key) left in a session export |
| govulncheck | A known vulnerability in the backend's Go modules or in the standard library it uses |
| `npm audit --audit-level=high` | A high or critical advisory in the web dependencies |
| Trivy (NFR-SEC-07) | A HIGH or CRITICAL vulnerability in an image compose runs: backend, web, db, or the opt-in devtools image |

**Image scan exceptions.** An exception goes only into `.trivyignore.yaml`, limited to
one path, with its reason and an `expired_at` date. When the date passes, the finding
counts again and CI fails until someone looks again. Today there are none: the 26 that
covered the `gosu` binary of the upstream postgres image went when the db image started
to build `gosu` itself (D-15). The file stays, with an empty list, and the scan still
reads it. Trivy gets the images as saved tar files and never the Docker socket.

**Dependency updates** (NFR-SEC-08). Dependabot proposes monthly updates for the Go
modules, the npm packages, the GitHub Actions and the base image of every Dockerfile
(`.github/dependabot.yml`). Minor and patch updates are grouped into one pull request
per ecosystem, a major update stays outside the group (D-15 has the exceptions), and
each runs the full CI, scans included. It skips the majors that D-11 rules out
(vue-router 5 and TypeScript 7), and proposes only patch releases of nginx, which stays
on its stable line (1.30.x; 1.31 is mainline; sources in D-11). Moving to the next
stable line is done by hand. Dependabot *security alerts* are a separate repository
setting (Settings → Advanced Security, under "Security and quality", per GitHub's
"Configuring Dependabot alerts",
https://docs.github.com/en/code-security/dependabot/dependabot-alerts/configuring-dependabot-alerts,
checked 2026-11-29); this file does not turn them on. They are on for this repository.

**Security updates do not wait for the monthly run, except for images.** For a Go module,
an npm package or an action, Dependabot opens a pull request when the alert is raised
(this is on for the repository too). **For Docker images it opens none**: GitHub lists
docker's security updates as "Not supported"
(https://docs.github.com/en/code-security/reference/supply-chain-security/supported-ecosystems-and-repositories,
checked 2026-12-24). Between two monthly runs only Trivy finds a vulnerable image, among
the four it scans, and it runs only in CI, on a pull request or a push to `main`, or with
`make trivy`. While nobody pushes, nothing reports it. The toolchain images of the tests
are not scanned.

**The db image is for local development only.** It is the upstream postgres image with
its Alpine packages upgraded and its `gosu` built again with the backend's Go, from the
release's source, pinned by checksum. A real deployment uses a managed Postgres service, so
neither its `gosu` nor the local password reaches production.

**Links in the messages** (FR-CNT-15, FR-CNT-16, NFR-SEC-05). The SMS short link
`/r/{code}` redirects only to the campaign URL stored at approval; no query parameter,
header or text from the brief or the LLM can change where it goes. The email unsubscribe
link `/api/unsubscribe/{token}` shows a page that asks, and only its POST unsubscribes,
so a mail scanner that opens the link changes nothing. The same POST takes the one-click
request of RFC 8058, and every email names the link in the `List-Unsubscribe` and
`List-Unsubscribe-Post` headers (the provider payload carries them, FR-SND-03), which
Gmail asks of senders of 5,000 or more messages a day and Yahoo of bulk senders
(https://www.rfc-editor.org/rfc/rfc8058, https://support.google.com/a/answer/81126,
https://senders.yahooinc.com/best-practices/, checked 2026-11-30; the quotes are in
SPEC §13). The RFC needs an HTTPS link, so `APP_ENV=production` refuses a plain-http
`PUBLIC_BASE_URL`; the DKIM signature that must cover the headers is the sending
provider's, and the mock signs nothing.

**Hardening.** The backend runs on distroless as a non-root user, with a read-only root
filesystem and no capabilities. Every port is published to 127.0.0.1 only, and the
`db` service publishes none: Postgres is reachable from the host only through the
opt-in `db-proxy` below. nginx sends a strict Content-Security-Policy with no inline
scripts.

**Developer tools** (D-28). The opt-in `devtools` profile adds Swagger UI on
127.0.0.1:8088 and a proxy to Postgres on 127.0.0.1:5433; neither runs unless asked
for. While the proxy runs, any program on the same machine can log in to the local
database with its public development password (D-12) and write to it, which is why it
binds 127.0.0.1 only and the `db` service still publishes nothing. Swagger UI's "Try it
out" acts on the local data as the app does. Both run nginx unprivileged, read-only,
with no capabilities, from an image that `make trivy` scans; Swagger UI's page allows
only its own origin and sends nothing off the machine.
