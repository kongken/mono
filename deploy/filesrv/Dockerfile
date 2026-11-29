FROM golang:1.26 AS build
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
# filesrv, the storage bootstrap tool and the shared platform code only: the build fails if
# filesrv ever imports the BFF or a product service.
COPY cmd/filesrv cmd/filesrv
COPY cmd/storage-init cmd/storage-init
COPY internal/filesrv internal/filesrv
COPY internal/platform internal/platform
# Shared migration discovery (internal/platform/migrations) is tested during this build.
COPY migrations/timeline migrations/timeline
COPY migrations/tripmap migrations/tripmap
# Generated gRPC contracts shared with the BFF.
COPY pkg pkg
COPY migrations/filesrv migrations/filesrv
# The configuration tests validate the shipped example.
COPY config.filesrv.example.yaml config.filesrv.example.yaml
# Tests that need PostgreSQL skip themselves when no test server is configured;
# `make test-integration` runs them against real servers.
RUN go test ./internal/filesrv/... ./internal/platform/... ./cmd/filesrv/... ./cmd/storage-init/...
RUN CGO_ENABLED=0 go build -trimpath -o /filesrv ./cmd/filesrv \
 && CGO_ENABLED=0 go build -trimpath -o /storage-init ./cmd/storage-init

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /filesrv /filesrv
# One-off bucket bootstrap (bucket, browser upload CORS, staging expiry). Run it with
# `--entrypoint /storage-init` and the same mounted configuration; see docs/backend.md.
COPY --from=build /storage-init /storage-init
ENV PORT=18090 BUTTERFLY_CONFIG_TYPE=file BUTTERFLY_CONFIG_FILE_PATH=/config/config.yaml
# 18090: /ping and /readyz; 18091: internal gRPC. Neither is for the public internet.
EXPOSE 18090 18091
ENTRYPOINT ["/filesrv"]
