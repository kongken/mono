FROM golang:1.26 AS build
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
# billing and the shared platform code only: the build fails if billing ever
# imports another service or the BFF.
COPY cmd/billing cmd/billing
COPY internal/billing internal/billing
COPY internal/platform internal/platform
# Shared migration discovery is tested with the platform code.
COPY migrations/timeline migrations/timeline
COPY migrations/tripmap migrations/tripmap
COPY migrations/billing migrations/billing
COPY config.billing.example.yaml ./
COPY pkg pkg
RUN go test ./internal/billing/... ./internal/platform/... ./cmd/billing/...
RUN CGO_ENABLED=0 go build -trimpath -o /billing ./cmd/billing

# The image holds no configuration and no Stripe key: both are mounted at run time.
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /billing /billing
ENV PORT=18096 BUTTERFLY_CONFIG_TYPE=file BUTTERFLY_CONFIG_FILE_PATH=/config/config.yaml
EXPOSE 18096 18097
ENTRYPOINT ["/billing"]
