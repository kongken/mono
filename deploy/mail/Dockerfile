FROM golang:1.26 AS build
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
# mail and the shared platform code only: the build fails if mail ever
# imports another service or the BFF.
COPY cmd/mail cmd/mail
COPY internal/mail internal/mail
COPY internal/platform internal/platform
# Shared migration discovery is tested with the platform code.
COPY migrations/timeline migrations/timeline
COPY migrations/tripmap migrations/tripmap
COPY migrations/mail migrations/mail
COPY config.mail.example.yaml ./
COPY pkg pkg
RUN go test ./internal/mail/... ./internal/platform/... ./cmd/mail/...
RUN CGO_ENABLED=0 go build -trimpath -o /mail ./cmd/mail

# The image holds no configuration and no Google key: both are mounted at run time.
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /mail /mail
ENV PORT=18094 BUTTERFLY_CONFIG_TYPE=file BUTTERFLY_CONFIG_FILE_PATH=/config/config.yaml
EXPOSE 18094 18095
ENTRYPOINT ["/mail"]
