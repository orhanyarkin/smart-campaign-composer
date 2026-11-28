# Toolbox image: the one place where tests, lint and repo scripts run, so the host
# needs only Docker (with compose v2), make and git (NFR-OPS-03).
FROM zricethezav/gitleaks:v8.30.1 AS gitleaks
# Built with go1.27.0, so it can analyse a go 1.27 module.
FROM golangci/golangci-lint:v2.15.0 AS golangci

FROM golang:1.27.4-trixie

RUN apt-get update \
 && apt-get install -y --no-install-recommends jq shellcheck \
 && rm -rf /var/lib/apt/lists/*

# Known vulnerabilities in the Go dependencies and the standard library.
RUN GOBIN=/usr/local/bin go install golang.org/x/vuln/cmd/govulncheck@v1.10.0 \
 && rm -rf /root/.cache/go-build /go/pkg/mod

# Static binaries, so they run unchanged on this Debian base.
COPY --from=gitleaks /usr/bin/gitleaks /usr/local/bin/gitleaks
COPY --from=golangci /usr/bin/golangci-lint /usr/local/bin/golangci-lint

# The repo is bind-mounted read-only at /src with the host user's ownership.
RUN git config --global --add safe.directory /src

WORKDIR /src
