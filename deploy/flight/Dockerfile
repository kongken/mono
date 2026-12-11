FROM golang:1.26 AS build
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
# flight and the shared platform code only: the build fails if flight ever imports another service or the BFF.
# Generated contracts (pkg) are the only other code. No airport data is copied: the service loads a catalog file
# that the operator mounts read-only at run time (docs/flight/preview.md); the importer's golden fixtures under
# internal/flight/catalog/testdata are synthetic test inputs that stay in the build stage and never reach the image.
COPY cmd/flight cmd/flight
COPY internal/flight internal/flight
COPY internal/platform internal/platform
COPY pkg pkg
# Shared migration discovery (internal/platform/migrations) is tested during every isolated service build; only the
# static SQL directories it compares are copied, no business code.
COPY migrations/timeline migrations/timeline
COPY migrations/tripmap migrations/tripmap
# The service's example configuration is checked against its own validation.
COPY config.flight.example.yaml config.flight.example.yaml
RUN go test ./internal/flight/... ./internal/platform/... ./cmd/flight/...
RUN CGO_ENABLED=0 go build -trimpath -o /flight ./cmd/flight

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /flight /flight
# 18092: HTTP probes (/ping, /readyz); 18093: signed internal gRPC. Neither is for the internet: publish neither.
ENV PORT=18092 BUTTERFLY_CONFIG_TYPE=file BUTTERFLY_CONFIG_FILE_PATH=/config/config.yaml
EXPOSE 18092 18093
ENTRYPOINT ["/flight"]
