.PHONY: filesrv-migration ent-filesrv mail-migration ent-mail dev-mail billing-migration ent-billing dev-billing dev-filesrv dev-flight metro-migration timeline-migration bff-migration usersrv-migration build test ent ent-bff ent-metro ent-timeline ent-usersrv buf dev dev-bff dev-tripmap dev-metro dev-timeline dev-usersrv dev-metro-web dev-secrets deps-up deps-down storage-init migration vapid-keys check-import-boundaries check-docs metro-osm-geo

build:
	go build -o bin/bff ./cmd/bff
	go build -o bin/tripmap ./cmd/tripmap
	go build -o bin/metro ./cmd/metro
	go build -o bin/timeline ./cmd/timeline
	go build -o bin/usersrv ./cmd/usersrv
	go build -o bin/filesrv ./cmd/filesrv
	go build -o bin/mail ./cmd/mail
	go build -o bin/billing ./cmd/billing
	go build -o bin/usersrv-admin ./cmd/usersrv-admin
	go build -o bin/flight ./cmd/flight
	go build -o bin/flight-import-airports ./cmd/flight-import-airports
	go build -o bin/flight-import-ourairports ./cmd/flight-import-ourairports
	go build -o bin/flight-airportdb ./cmd/flight-airportdb
	go build -o bin/flight-check-airlines ./cmd/flight-check-airlines
	go build -o bin/metro-osm-build ./cmd/metro-osm-build

test:
	go test ./...

check-import-boundaries:
	go test ./internal/platform/moduleboundary/ -count=1

check-docs:
	./scripts/check-doc-links.sh

ent:
	go generate ./internal/tripmap/ent

ent-bff:
	go generate ./internal/bff/ent

ent-metro:
	go generate ./internal/metro/ent

ent-timeline:
	go generate ./internal/timeline/ent

ent-usersrv:
	go generate ./internal/usersrv/ent

ent-filesrv:
	go generate ./internal/filesrv/ent

ent-mail:
	go generate ./internal/mail/ent

ent-billing:
	go generate ./internal/billing/ent

buf:
	buf generate
	node scripts/normalize-generated-api.mjs

# Writes the next versioned migration into migrations/tripmap/ after an Ent schema change.
# DEV_DSN only needs CREATEDB; a scratch database is created and dropped.
# Usage: make migration NAME=add_something DEV_DSN='postgres://...'
migration:
	go run ./cmd/migrate-gen -name "$(NAME)" -dev "$(DEV_DSN)" -dir migrations/tripmap

bff-migration:
	go run ./cmd/migrate-gen -name "$(NAME)" -dev "$(DEV_DSN)" -dir migrations/bff

# Same for the metro business database (migrations/metro/).
metro-migration:
	go run ./cmd/migrate-gen -name "$(NAME)" -dev "$(DEV_DSN)" -dir migrations/metro

# Same for the usersrv account database (migrations/usersrv/).
usersrv-migration:
	go run ./cmd/migrate-gen -name "$(NAME)" -dev "$(DEV_DSN)" -dir migrations/usersrv

# Same for the filesrv database (migrations/filesrv/).
filesrv-migration:
	go run ./cmd/migrate-gen -name "$(NAME)" -dev "$(DEV_DSN)" -dir migrations/filesrv

# Same for the mail business database (migrations/mail/).
mail-migration:
	go run ./cmd/migrate-gen -name "$(NAME)" -dev "$(DEV_DSN)" -dir migrations/mail

# Same for the billing database (migrations/billing/).
billing-migration:
	go run ./cmd/migrate-gen -name "$(NAME)" -dev "$(DEV_DSN)" -dir migrations/billing

timeline-migration:
	go run ./cmd/migrate-gen -name "$(NAME)" -dev "$(DEV_DSN)" -dir migrations/timeline

# Writes dev-secrets/: the BFF's Ed25519 signing key pair (kid dev-1).
# Local examples use h2c, so no TLS certificates are generated. For TLS use
# `go run ./cmd/dev-secrets -tls`; add -force to explicitly rotate existing files.
dev-secrets:
	go run ./cmd/dev-secrets

# Configs are ignored locally, so make dev can safely use them for credentials.
# The BFF is the entry on 18081 (the Vite proxy target); tripmap listens on 18082 (HTTP) and
# 18083 (gRPC over h2c in local examples, config grpc.listen) behind it. metro is the second
# product: 18084 (HTTP) and 18085 (gRPC); it needs its own database (see config.metro.example.yaml).
# Run `make dev-secrets` first, or configure matching inline signing keys.
dev:
	$(MAKE) -j6 dev-bff dev-tripmap dev-metro dev-timeline dev-usersrv dev-filesrv

dev-bff:
	BUTTERFLY_CONFIG_TYPE=file BUTTERFLY_CONFIG_FILE_PATH=./config.bff.yaml PORT=18081 go run ./cmd/bff

dev-tripmap:
	BUTTERFLY_CONFIG_TYPE=file BUTTERFLY_CONFIG_FILE_PATH=./config.tripmap.yaml PORT=18082 go run ./cmd/tripmap

dev-metro:
	BUTTERFLY_CONFIG_TYPE=file BUTTERFLY_CONFIG_FILE_PATH=./config.metro.yaml PORT=18084 go run ./cmd/metro

# The internal account service (usersrv): HTTP 18086 (/ping, /readyz) and gRPC 18087. It needs its
# own database and Redis (see config.usersrv.example.yaml). The BFF requires it (upstreams.usersrv),
# so `make dev` starts it too.
dev-usersrv:
	BUTTERFLY_CONFIG_TYPE=file BUTTERFLY_CONFIG_FILE_PATH=./config.usersrv.yaml PORT=18086 go run ./cmd/usersrv

# The internal file service (filesrv): HTTP 18090 (/ping, /readyz) and gRPC 18091. It is the only
# service with S3 settings and needs its own database (see config.filesrv.example.yaml); the BFF
# reaches it through upstreams.filesrv, and tripmap/timeline media need it.
dev-filesrv:
	BUTTERFLY_CONFIG_TYPE=file BUTTERFLY_CONFIG_FILE_PATH=./config.filesrv.yaml PORT=18090 go run ./cmd/filesrv

# flight needs the airport catalog first: go run ./cmd/flight-import-airports -input <airports.csv> -output airports.pilot.json
dev-flight:
	BUTTERFLY_CONFIG_TYPE=file BUTTERFLY_CONFIG_FILE_PATH=./config.flight.yaml PORT=18092 go run ./cmd/flight

# mail (OzMail) needs a Google Workspace service account (see config.mail.example.yaml): HTTP 18094 and gRPC 18095.
dev-mail:
	BUTTERFLY_CONFIG_TYPE=file BUTTERFLY_CONFIG_FILE_PATH=./config.mail.yaml PORT=18094 go run ./cmd/mail

# billing needs a Stripe test key and a webhook secret (see config.billing.example.yaml): HTTP 18096 and gRPC 18097.
dev-billing:
	BUTTERFLY_CONFIG_TYPE=file BUTTERFLY_CONFIG_FILE_PATH=./config.billing.yaml PORT=18096 go run ./cmd/billing

dev-timeline:
	BUTTERFLY_CONFIG_TYPE=file BUTTERFLY_CONFIG_FILE_PATH=./config.timeline.yaml PORT=18088 go run ./cmd/timeline

# The metro web app (Vite on 5174, proxying /api to the BFF on 18081 for browsing the catalogue).
# Signing in needs apps/metro/.env.local with VITE_API_BASE_URL (the BFF's public API base, e.g.
# http://localhost:18081/api) and VITE_OZID_ORIGIN (OzID's origin, e.g. http://localhost:5175); without
# them the sign-in button says the account center is not configured. Run it next to `make dev`.
dev-metro-web:
	npm run dev:metro

deps-up:
	docker compose up -d --wait

# Named volumes remain intact.
deps-down:
	docker compose down

# Builds the metro geographic package from explicit OSM bindings (docs/metro/osm-geo.md).
# Everything is an argument: this target never guesses a path or a build time.
#   make metro-osm-geo CATALOG=~/data/metro-catalog.json BUILT_AT=2026-12-31T09:00:00Z \
#        OUTPUT=~/data/metro-osm-geo/2026-12-31 EXTRACTS="~/data/osm/*.osm.pbf"
metro-osm-geo:
	@test -n "$(CATALOG)" && test -n "$(BUILT_AT)" && test -n "$(OUTPUT)" && test -n "$(EXTRACTS)" || \
	  { echo "set CATALOG, BUILT_AT, OUTPUT and EXTRACTS (docs/metro/osm-geo.md)" >&2; exit 2; }
	go run ./cmd/metro-osm-build -catalog "$(CATALOG)" -built-at "$(BUILT_AT)" -output "$(OUTPUT)" $(EXTRACTS)

# Prints a VAPID key pair for notification.web_push in config.tripmap.yaml.
vapid-keys:
	go run ./cmd/vapid-keygen

# Creates filesrv's bucket, the browser upload CORS rule and the staging expiry (reads config.filesrv.yaml).
# Needs the S3 service of `make deps-up`; the other services have no storage to provision.
storage-init:
	go run ./cmd/storage-init

# Only the isolated Compose development services, never a production DSN.
.PHONY: test-integration test-integration-usersrv
# internal/e2e runs the real BFF, usersrv, filesrv, tripmap and metro together, so it also needs the
# USERSRV_TEST_* settings (throwaway schemas and Redis key prefixes; without them every chain
# test skips, which is not a pass).
test-integration:
	TRIPMAP_TEST_POSTGRES_DSN='postgres://tripmap:tripmap-local@127.0.0.1:15432/tripmap?sslmode=disable' \
	TRIPMAP_TEST_REDIS_ADDR=127.0.0.1:16379 TRIPMAP_TEST_REDIS_PASSWORD=tripmap-local \
	USERSRV_TEST_POSTGRES_DSN='postgres://tripmap:tripmap-local@127.0.0.1:15432/tripmap?sslmode=disable' \
	USERSRV_TEST_REDIS_ADDR=127.0.0.1:16379 USERSRV_TEST_REDIS_PASSWORD=tripmap-local \
	FILESRV_TEST_S3_ENDPOINT=http://127.0.0.1:19000 FILESRV_TEST_S3_ACCESS_KEY=tripmap-local \
	FILESRV_TEST_S3_SECRET_KEY=tripmap-local-secret FILESRV_TEST_S3_BUCKET=tripmap E2E_REQUIRE_REAL_S3=1 \
	go test -v ./internal/tripmap/integration ./internal/tripmap/application ./internal/filesrv/integration ./internal/e2e

# The mail service (OzMail) against PostgreSQL, Redis and a local fake of Google; it never talks to Google.
.PHONY: test-integration-mail
test-integration-mail:
	TRIPMAP_TEST_POSTGRES_DSN='postgres://tripmap:tripmap-local@127.0.0.1:15432/tripmap?sslmode=disable' \
	TRIPMAP_TEST_REDIS_ADDR=127.0.0.1:16379 TRIPMAP_TEST_REDIS_PASSWORD=tripmap-local \
	USERSRV_TEST_POSTGRES_DSN='postgres://tripmap:tripmap-local@127.0.0.1:15432/tripmap?sslmode=disable' \
	USERSRV_TEST_REDIS_ADDR=127.0.0.1:16379 USERSRV_TEST_REDIS_PASSWORD=tripmap-local \
	go test -count=1 -v ./internal/mail/... && \
	TRIPMAP_TEST_POSTGRES_DSN='postgres://tripmap:tripmap-local@127.0.0.1:15432/tripmap?sslmode=disable' \
	TRIPMAP_TEST_REDIS_ADDR=127.0.0.1:16379 TRIPMAP_TEST_REDIS_PASSWORD=tripmap-local \
	USERSRV_TEST_POSTGRES_DSN='postgres://tripmap:tripmap-local@127.0.0.1:15432/tripmap?sslmode=disable' \
	USERSRV_TEST_REDIS_ADDR=127.0.0.1:16379 USERSRV_TEST_REDIS_PASSWORD=tripmap-local \
	go test -count=1 -v ./internal/e2e -run 'TestChain(Mail|ClosingTheAccountStops|WithoutMail)'

# The billing service against PostgreSQL and a local fake of Stripe; it never talks to Stripe. The chain
# tests also run the BFF, usersrv and mail with the fake Google.
.PHONY: test-integration-billing
test-integration-billing:
	TRIPMAP_TEST_POSTGRES_DSN='postgres://tripmap:tripmap-local@127.0.0.1:15432/tripmap?sslmode=disable' \
	go test -count=1 -v ./internal/billing/... && \
	TRIPMAP_TEST_POSTGRES_DSN='postgres://tripmap:tripmap-local@127.0.0.1:15432/tripmap?sslmode=disable' \
	TRIPMAP_TEST_REDIS_ADDR=127.0.0.1:16379 TRIPMAP_TEST_REDIS_PASSWORD=tripmap-local \
	USERSRV_TEST_POSTGRES_DSN='postgres://tripmap:tripmap-local@127.0.0.1:15432/tripmap?sslmode=disable' \
	USERSRV_TEST_REDIS_ADDR=127.0.0.1:16379 USERSRV_TEST_REDIS_PASSWORD=tripmap-local \
	go test -count=1 -v ./internal/e2e -run 'TestChainBilling'

# usersrv tests against PostgreSQL and Redis: every test gets a throwaway schema and a unique
# Redis key prefix, so the development data of the other services is never touched.
# Plain `make test` runs the same tests but skips the ones that need the servers.
test-integration-usersrv:
	USERSRV_TEST_POSTGRES_DSN='postgres://tripmap:tripmap-local@127.0.0.1:15432/tripmap?sslmode=disable' \
	USERSRV_TEST_REDIS_ADDR=127.0.0.1:16379 USERSRV_TEST_REDIS_PASSWORD=tripmap-local \
	go test -count=1 -v ./internal/usersrv/... ./cmd/usersrv-admin
