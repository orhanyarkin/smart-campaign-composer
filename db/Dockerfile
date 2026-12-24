# syntax=docker/dockerfile:1
# The database for local development and the tests: the upstream image with its Alpine
# packages upgraded, so fixed OS vulnerabilities do not wait for an upstream rebuild
# (NFR-SEC-07), and its gosu built again. The entrypoint is left as upstream ships it.
#
# Local development only: a real deployment uses a managed Postgres service (D-15).

# gosu, with which the entrypoint steps down from root to the postgres user. Upstream's
# binary is built with go1.24.6, whose standard library has known vulnerabilities; this
# is the same gosu version, built with the Go of the backend and the toolbox (a shell
# test keeps the three tags equal). The source is the release tag 1.20, commit
# 29b939aa5bd4dc588af765b8248f6e39150d2565, pinned by the checksum of its archive, and
# its own go.sum pins its two modules. The build flags are upstream's.
FROM golang:1.27.5-trixie AS gosu
ADD --checksum=sha256:207a2045e890d3ca3326027c5f585733085960b401a49dbc00e3bb628c054cf8 \
    https://github.com/tianon/gosu/archive/refs/tags/1.20.tar.gz /tmp/gosu.tar.gz
WORKDIR /src
RUN tar -xzf /tmp/gosu.tar.gz --strip-components=1 \
 && CGO_ENABLED=0 go build -mod=readonly -trimpath -ldflags='-d -w' -o /out/gosu .

FROM postgres:19.0-alpine
RUN apk upgrade --no-cache
COPY --from=gosu /out/gosu /usr/local/bin/gosu
