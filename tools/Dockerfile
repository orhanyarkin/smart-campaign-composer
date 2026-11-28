# Toolbox image: the one place where tests, lint and repo scripts run, so the host
# needs only Docker (with compose v2), make and git (NFR-OPS-03).
FROM zricethezav/gitleaks:v8.30.1 AS gitleaks

FROM golang:1.27.4-trixie

RUN apt-get update \
 && apt-get install -y --no-install-recommends jq shellcheck \
 && rm -rf /var/lib/apt/lists/*

# A static binary, so it runs unchanged on this Debian base.
COPY --from=gitleaks /usr/bin/gitleaks /usr/local/bin/gitleaks

# The repo is bind-mounted read-only at /src with the host user's ownership.
RUN git config --global --add safe.directory /src

WORKDIR /src
