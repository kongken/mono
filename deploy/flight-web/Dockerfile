# syntax=docker/dockerfile:1
FROM node:24-alpine AS build
WORKDIR /app
# Workspace manifests first so the dependency layer is cached until one changes. Only what the lockfile needs for
# this application: a workspace whose directory is missing is simply left out of the install.
COPY package.json package-lock.json ./
COPY apps/flight/package.json apps/flight/package.json
COPY packages/ui/package.json packages/ui/package.json
COPY packages/api-client/package.json packages/api-client/package.json
COPY packages/map-core/package.json packages/map-core/package.json
RUN npm ci
COPY packages/ui packages/ui
COPY packages/api-client packages/api-client
COPY packages/map-core packages/map-core
# The browser tests (apps/flight/tests) are not needed to build the image.
COPY apps/flight/index.html apps/flight/vite.config.ts apps/flight/tsconfig.json apps/flight/tsconfig.app.json apps/flight/tsconfig.node.json apps/flight/
COPY apps/flight/src apps/flight/src
COPY apps/flight/public apps/flight/public
COPY apps/flight/scripts apps/flight/scripts
# The BFF's canonical public API base (https://api.example.com/api) is a public build setting with no default:
# the page calls that address directly and anonymously, never a same-origin proxy of this site, and a build
# without a valid one fails instead of shipping a page with nothing to ask (and never uses synthetic airports).
ARG VITE_API_BASE_URL
ENV VITE_API_BASE_URL=$VITE_API_BASE_URL
# The global airport directory (VITE_FLIGHT_DIRECTORY=1) is likewise an opt-in build-time switch and is deliberately
# NOT a build argument here: the published example image never contains it. A real build that turns it on is made
# outside this template (see docs/flight/web.md, "全部机场目录").
# The optional airport map (VITE_FLIGHT_MAP_STYLE_URL) is a second build-time switch and is deliberately NOT a build
# argument here: this image is the example build check, and a build without it has no map code and makes no map
# request. A real deployment that wants the map sets it in its own build (docs/flight/web.md).
RUN npm run test:map-core && npm run test:flight && npm run build:flight

FROM nginx:stable-alpine
COPY deploy/flight-web/default.conf.template /etc/nginx/templates/default.conf.template
COPY --from=build /app/apps/flight/dist /usr/share/nginx/html
EXPOSE 80
