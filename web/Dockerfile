# syntax=docker/dockerfile:1

# The build context is web/.

FROM node:26.13.1-alpine AS deps
WORKDIR /app
COPY package.json package-lock.json ./
RUN --mount=type=cache,target=/root/.npm npm ci

# Runs `npm test`, `npm run lint` and `npm run typecheck` in a container.
FROM deps AS dev
COPY . .

FROM dev AS build
RUN npm run build

# The browser tests: the pinned Playwright image has the browsers that match
# @playwright/test 1.65.1, and Node 26.
FROM mcr.microsoft.com/playwright:v1.65.1-noble AS e2e
WORKDIR /app
COPY package.json package-lock.json ./
RUN --mount=type=cache,target=/root/.npm npm ci
COPY . .
CMD ["npx", "playwright", "test"]

# The README demo (NFR-OPS-09, D-30): the same Playwright image with ffmpeg and
# gifsicle, which make the GIF. Only `make demo` and `make demo-gif` build it, never CI.
# The packages come before the code, so a change to the code does not install them again.
FROM mcr.microsoft.com/playwright:v1.65.1-noble AS demo
RUN apt-get update \
  && apt-get install -y --no-install-recommends ffmpeg gifsicle \
  && rm -rf /var/lib/apt/lists/*
WORKDIR /app
COPY package.json package-lock.json ./
RUN --mount=type=cache,target=/root/.npm npm ci
COPY . .

# The default target, last: nginx serving the build. The Alpine packages are upgraded so
# fixed OS vulnerabilities do not wait for an upstream rebuild (NFR-SEC-07).
FROM nginx:1.30.8-alpine
RUN apk upgrade --no-cache
COPY nginx.conf /etc/nginx/conf.d/default.conf
COPY --from=build /app/dist /usr/share/nginx/html
EXPOSE 8080
