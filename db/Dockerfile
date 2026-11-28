# The database for local development and the tests: the upstream image with its Alpine
# packages upgraded, so fixed OS vulnerabilities do not wait for an upstream rebuild
# (NFR-SEC-07). The entrypoint is left as upstream ships it.
#
# Local development only: a real deployment uses a managed Postgres service (D-15). The
# gosu binary in this image has known Go standard-library vulnerabilities that are
# accepted, with a reason and an expiry each, in .trivyignore.yaml.
FROM postgres:19.0-alpine
RUN apk upgrade --no-cache
