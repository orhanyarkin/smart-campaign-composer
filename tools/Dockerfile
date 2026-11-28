# Toolbox image: the one place where tests, lint and repo scripts run, so the host
# needs only Docker (with compose v2), make and git (NFR-OPS-03).
FROM golang:1.27.4-trixie

RUN apt-get update \
 && apt-get install -y --no-install-recommends jq shellcheck \
 && rm -rf /var/lib/apt/lists/*

# The repo is bind-mounted read-only at /src with the host user's ownership.
RUN git config --global --add safe.directory /src

WORKDIR /src
