# syntax=docker/dockerfile:1
FROM node:24-alpine AS build
WORKDIR /app
# Workspace manifests first so the dependency layer is cached until one changes.
COPY package.json package-lock.json ./
COPY apps/mail/package.json apps/mail/package.json
COPY packages/account/package.json packages/account/package.json
COPY packages/mail-core/package.json packages/mail-core/package.json
COPY packages/ui/package.json packages/ui/package.json
COPY packages/api-client/package.json packages/api-client/package.json
RUN npm ci -w @kongken/mail -w @kongken/account -w @kongken/mail-core -w @kongken/ui -w @kongken/api-client --include-workspace-root
COPY packages/account packages/account
COPY packages/mail-core packages/mail-core
COPY packages/ui packages/ui
COPY packages/api-client packages/api-client
# The browser tests (apps/mail/tests) are not needed to build the image.
COPY apps/mail/index.html apps/mail/vite.config.ts apps/mail/tsconfig.json apps/mail/tsconfig.app.json apps/mail/tsconfig.node.json apps/mail/
COPY apps/mail/src apps/mail/src
COPY apps/mail/public apps/mail/public
# Both addresses are public build settings with no default: the BFF's canonical public API base (the
# session Cookie belongs to that host) and the OzID origin. A missing or malformed value fails the build.
ARG VITE_API_BASE_URL
ARG VITE_OZID_ORIGIN
ENV VITE_API_BASE_URL=$VITE_API_BASE_URL VITE_OZID_ORIGIN=$VITE_OZID_ORIGIN
RUN npm run test:mail && npm run build:mail

FROM nginx:stable-alpine
# API_ORIGIN is the origin of VITE_API_BASE_URL (scheme, host, port): the only address the page's
# Content-Security-Policy lets scripts connect to. The container does not start without it.
ENV API_ORIGIN= NGINX_ENVSUBST_FILTER=API_ORIGIN
COPY deploy/mail-web/default.conf.template /etc/nginx/templates/default.conf.template
COPY deploy/mail-web/19-require-api-origin.sh /docker-entrypoint.d/19-require-api-origin.sh
RUN chmod +x /docker-entrypoint.d/19-require-api-origin.sh
COPY --from=build /app/apps/mail/dist /usr/share/nginx/html
EXPOSE 80
