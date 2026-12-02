# The developer tools of the `devtools` compose profile (D-28), for local development
# only. One image, two services:
#   - api-docs: Swagger UI for backend/api/openapi.yaml, and a proxy that sends every
#     api route to the api, so "Try it out" stays on one origin (no CORS);
#   - db-proxy: a TCP proxy to the database, for a client such as DBeaver.
# compose picks the service's nginx configuration with `-c`.
#
# Swagger UI's own image is not run: its nginx and Alpine packages had HIGH and
# CRITICAL findings in Trivy (2026-12-02). Only its built files are copied, pinned by
# digest, onto the nginx the web image runs, with its Alpine packages upgraded
# (NFR-SEC-07).
FROM swaggerapi/swagger-ui:v5.36.0@sha256:a6c9dae9b7bf7aa691ad8cf76574d0a9c3c8ce6e0d3946d6bb55acc36f24c4e5 AS swagger-ui

FROM nginx:1.30.8-alpine
RUN apk upgrade --no-cache
RUN rm -f /etc/nginx/conf.d/default.conf
COPY --from=swagger-ui \
     /usr/share/nginx/html/swagger-ui.css \
     /usr/share/nginx/html/swagger-ui-bundle.js \
     /usr/share/nginx/html/swagger-ui-standalone-preset.js \
     /usr/share/nginx/html/swagger-ui-bundle.js.LICENSE.txt \
     /usr/share/nginx/html/favicon-32x32.png \
     /usr/share/nginx/html/favicon-16x16.png \
     /srv/docs/
COPY index.html index.css swagger-initializer.js /srv/docs/
COPY api-docs.conf db-proxy.conf /etc/nginx/
# Unprivileged: both services listen above 1024 and write only to /tmp, which compose
# mounts as a tmpfs on a read-only root.
USER nginx
ENTRYPOINT ["nginx", "-g", "daemon off;"]
CMD ["-c", "/etc/nginx/api-docs.conf"]
