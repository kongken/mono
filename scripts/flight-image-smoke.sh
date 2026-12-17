#!/usr/bin/env bash
# Image acceptance for the flight preview (docs/flight/preview.md): the flight service image (deploy/flight) and
# the flight-web page image (deploy/flight-web). Only reserved example addresses and the importer's SYNTHETIC test
# fixture are used; nothing is published and no real data, domain or secret is involved.
#
#   scripts/flight-image-smoke.sh        # needs a working `docker`, go and curl; run by CI (flight-images)
set -euo pipefail
cd "$(dirname "$0")/.."

API_BASE="https://api.example.com/api"
SERVICE_IMAGE="${SERVICE_IMAGE:-flight:smoke}"
WEB_IMAGE="${WEB_IMAGE:-flight-web:smoke}"
tmp="$(mktemp -d)"
containers=()
failures=0

cleanup() {
  for c in "${containers[@]:-}"; do [ -n "$c" ] && docker rm -f "$c" >/dev/null 2>&1 || true; done
  rm -rf "$tmp"
}
trap cleanup EXIT

pass() { echo "ok   $*"; }
fail() { echo "FAIL $*" >&2; failures=$((failures + 1)); }
check() { # check <description> <command...>
  local what="$1"
  shift
  if "$@"; then pass "$what"; else fail "$what"; fi
}
contains() { grep -rqF -- "$1" "$2"; } # contains <text> <dir>
code() { curl -s -o /dev/null -w '%{http_code}' "$1"; }
header() { curl -s -D - -o /dev/null "$1" | tr -d '\r' | grep -i "^$2:" | head -n1; } # header <url> <name>
wait_for() { # wait_for <url>: succeeds once it answers 2xx
  for _ in $(seq 1 60); do
    if curl -fsS "$1" >/dev/null 2>&1; then return 0; fi
    sleep 0.5
  done
  return 1
}

# =============================== flight-web (the page) ===============================
docker build -f deploy/flight-web/Dockerfile --build-arg "VITE_API_BASE_URL=$API_BASE" -t "$WEB_IMAGE" .

must_fail() { # must_fail <description> <build args...>
  local what="$1"
  shift
  if docker build -q -f deploy/flight-web/Dockerfile "$@" -t "$WEB_IMAGE-bad" . >"$tmp/bad.log" 2>&1; then
    fail "$what must fail the build"
  else
    pass "$what fails the build"
  fi
}
must_fail "a build without an API address"
must_fail "a build with a relative VITE_API_BASE_URL" --build-arg "VITE_API_BASE_URL=/api"
must_fail "a build with a non-loopback http VITE_API_BASE_URL" --build-arg "VITE_API_BASE_URL=http://api.example.com/api"

cid="$(docker create "$WEB_IMAGE")"
containers+=("$cid")
mkdir -p "$tmp/dist"
docker cp "$cid:/usr/share/nginx/html/." "$tmp/dist"
check "the page image ships an index page" test -s "$tmp/dist/index.html"
check "the configured BFF address is in the bundle" contains "$API_BASE" "$tmp/dist"
if grep -rlE "Synthetic Hong Kong|Synthetic Lantern|synthetic-airlines.example|合成航司测试数据|__flightFake|ZZZA|Synthetic Alpha International|Synthetic Gamma Closed|synthetic-snapshot" "$tmp/dist" >/dev/null 2>&1; then
  fail "the page image contains synthetic airports, airlines or test hooks"
else
  pass "the page image contains no synthetic airports, airlines or test hooks"
fi

cid="$(docker run -d -p 127.0.0.1::80 "$WEB_IMAGE")"
containers+=("$cid")
port="$(docker port "$cid" 80/tcp | head -n1 | sed 's/.*://')"
WEB_URL="http://127.0.0.1:$port"
if ! wait_for "$WEB_URL/healthz"; then
  echo "the page container did not become ready:" >&2
  docker logs "$cid" >&2 || true
  exit 1
fi
check "/healthz answers" test "$(code "$WEB_URL/healthz")" = 200
check "the start page is served" test "$(code "$WEB_URL/")" = 200
check "an airport detail address is served by the single page" test "$(code "$WEB_URL/?airport=HKG")" = 200
check "there is no same-origin /api (the page calls the BFF's own address)" test "$(code "$WEB_URL/api/bff.flight.v1.AirportService/GetAirport")" = 404
check "the page sends nosniff" test "$(header "$WEB_URL/" x-content-type-options)" = "X-Content-Type-Options: nosniff"

# =============================== flight (the service) ===============================
docker build -f deploy/flight/Dockerfile -t "$SERVICE_IMAGE" .

# What is inside: the one binary and the base image's own files, never airport data, configuration or keys.
cid="$(docker create "$SERVICE_IMAGE")"
containers+=("$cid")
docker export "$cid" | tar -t >"$tmp/files.txt"
check "the service binary is in the image" grep -qx "flight" "$tmp/files.txt"
if grep -Ei "airports|catalog|\.pem$|\.key$|\.pub$|config\.yaml$|\.env$" "$tmp/files.txt" >"$tmp/leak.txt"; then
  echo "unexpected files in the service image:" >&2
  cat "$tmp/leak.txt" >&2
  fail "the service image holds no airport data, configuration or keys"
else
  pass "the service image holds no airport data, configuration or keys"
fi

# Run it the way the preview does: configuration and catalogue as read-only mounts. The catalogue here is the
# importer's synthetic test fixture, the transport is loopback-grade h2c, and the key pair is throwaway: this only
# shows that the image starts, serves its probes and refuses a missing catalogue.
mkdir -p "$tmp/run/secrets" "$tmp/run/catalog"
go run ./cmd/dev-secrets -dir "$tmp/run/secrets" >/dev/null
cp internal/flight/catalog/testdata/pilot.golden.json "$tmp/run/catalog/airports.pilot.json"
cat >"$tmp/run/config.yaml" <<'YAML'
catalog:
  path: /catalog/airports.pilot.json
grpc:
  listen: 0.0.0.0:18093
  transport: h2c
internal_auth:
  issuer: tripmap-bff
  audience: flight
  trusted_keys:
    - kid: dev-1
      public_key_file: /secrets/bff.pub
YAML
# The image runs as a non-root user: the mounted files only need to be readable.
chmod -R a+rX "$tmp/run"

cid="$(docker run -d -p 127.0.0.1::18092 \
  -v "$tmp/run/config.yaml:/config/config.yaml:ro" \
  -v "$tmp/run/catalog:/catalog:ro" \
  -v "$tmp/run/secrets:/secrets:ro" \
  "$SERVICE_IMAGE")"
containers+=("$cid")
port="$(docker port "$cid" 18092/tcp | head -n1 | sed 's/.*://')"
SVC_URL="http://127.0.0.1:$port"
if ! wait_for "$SVC_URL/readyz"; then
  echo "the service container did not become ready:" >&2
  docker logs "$cid" >&2 || true
  exit 1
fi
check "/readyz is ready with a valid catalogue" curl -fsS "$SVC_URL/readyz" -o "$tmp/readyz.json"
check "/readyz reports the airport catalogue" grep -q "airport_catalog" "$tmp/readyz.json"
check "/ping answers" test "$(code "$SVC_URL/ping")" = 200
check "there is no business path on the HTTP port" test "$(code "$SVC_URL/airports")" = 404

# A missing catalogue: the process must stop and never answer ready.
mkdir -p "$tmp/empty"
chmod a+rx "$tmp/empty"
cid="$(docker run -d \
  -v "$tmp/run/config.yaml:/config/config.yaml:ro" \
  -v "$tmp/empty:/catalog:ro" \
  -v "$tmp/run/secrets:/secrets:ro" \
  "$SERVICE_IMAGE")"
containers+=("$cid")
status="$(docker wait "$cid")"
check "a missing catalogue stops the service with a non-zero status" test "$status" != 0

if [ "$failures" -gt 0 ]; then
  echo "$failures check(s) failed" >&2
  exit 1
fi
echo "all flight image checks passed"
