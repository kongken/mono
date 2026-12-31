# syntax=docker/dockerfile:1
FROM node:24-alpine AS build
WORKDIR /app
# Workspace manifests first so the dependency layer is cached until one changes.
COPY package.json package-lock.json ./
COPY apps/metro/package.json apps/metro/package.json
COPY apps/trip-map/package.json apps/trip-map/package.json
COPY apps/admin/package.json apps/admin/package.json
COPY apps/ozid/package.json apps/ozid/package.json
COPY packages/ui/package.json packages/ui/package.json
COPY packages/api-client/package.json packages/api-client/package.json
COPY packages/geo-data/package.json packages/geo-data/package.json
COPY packages/fixtures/package.json packages/fixtures/package.json
COPY packages/metro-core/package.json packages/metro-core/package.json
COPY packages/map-core/package.json packages/map-core/package.json
RUN npm ci
COPY packages packages
# The browser tests (apps/metro/tests) are not needed to build the image.
COPY apps/metro/index.html apps/metro/vite.config.ts apps/metro/tsconfig.json apps/metro/tsconfig.app.json apps/metro/tsconfig.node.json apps/metro/
COPY apps/metro/src apps/metro/src
COPY apps/metro/public apps/metro/public
COPY apps/metro/scripts apps/metro/scripts
# Both addresses are public build settings with no default: the BFF's canonical public API base
# (https://api.example.com/api; the session Cookie belongs to that host, so a same-origin /api proxy of this site
# cannot carry the shared sign-in) and the OzID origin (https://id.example.com; every account page is OzID's).
# A missing or malformed value fails the build.
ARG VITE_API_BASE_URL
ARG VITE_OZID_ORIGIN
# Optional: the vector style of the geographic city map (https://tiles.example.test/styles/liberty). Unset, the image
# has no map tab and no map code; a value that cannot be used fails the build (docs/metro/features.md).
ARG VITE_METRO_MAP_STYLE_URL
# Optional, and only meaningful with the style above: the base address of the static geographic package
# (https://geo.example.test/metro). Unset, the map stays the plain base map and no package file is ever requested; a
# package address without a map style fails the build, because there would be nothing to draw the network on.
ARG VITE_METRO_GEOJSON_BASE_URL
ENV VITE_API_BASE_URL=$VITE_API_BASE_URL VITE_OZID_ORIGIN=$VITE_OZID_ORIGIN VITE_METRO_MAP_STYLE_URL=$VITE_METRO_MAP_STYLE_URL VITE_METRO_GEOJSON_BASE_URL=$VITE_METRO_GEOJSON_BASE_URL
RUN npm run test:map-core && npm run test:metro && npm run build:metro

FROM nginx:stable-alpine
ENV BACKEND_UPSTREAM=bff:18081 NGINX_ENVSUBST_FILTER=BACKEND_UPSTREAM
COPY deploy/metro-web/default.conf.template /etc/nginx/templates/default.conf.template
COPY --from=build /app/apps/metro/dist /usr/share/nginx/html
EXPOSE 80
