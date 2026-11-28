# syntax=docker/dockerfile:1
# One image holds every backend binary (api, worker, mockprovider, migrate, seed);
# compose picks the binary per service.
FROM golang:1.27.4-trixie AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/ ./cmd/...

# Static binaries on distroless: no shell, no package manager, a non-root user. The
# binaries probe themselves for the healthcheck (`<binary> healthcheck`). No secret is
# baked in: every setting comes from the environment at run time.
FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
COPY --from=build /out/ /app/
USER nonroot:nonroot
