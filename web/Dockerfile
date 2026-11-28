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

FROM nginx:1.30.8-alpine
COPY nginx.conf /etc/nginx/conf.d/default.conf
COPY --from=build /app/dist /usr/share/nginx/html
EXPOSE 8080
