#!/usr/bin/env bash
# Container acceptance for the mail-web image (deploy/mail-web): it builds only with both public
# addresses, starts only with a usable API_ORIGIN, and sends the Content-Security-Policy that keeps
# the script of a mail from running. Reserved example addresses only; nothing is published.
#
#   scripts/mail-web-smoke.sh                                # needs docker and curl
#   IMAGE=mail-web:dev SKIP_BUILD=1 scripts/mail-web-smoke.sh   # test an image that is already built
set -euo pipefail
cd "$(dirname "$0")/.."

IMAGE="${IMAGE:-mail-web:smoke}"
failures=0
cid=""
trap '[ -z "$cid" ] || docker rm -f "$cid" >/dev/null 2>&1' EXIT
ok() { if "${@:2}"; then echo "ok   $1"; else echo "FAIL $1" >&2; failures=$((failures + 1)); fi; }

if [ "${SKIP_BUILD:-}" != "1" ]; then
  docker build -f deploy/mail-web/Dockerfile --build-arg VITE_API_BASE_URL=https://api.example.com/api --build-arg VITE_OZID_ORIGIN=https://id.example.com -t "$IMAGE" .
  if docker build -q -f deploy/mail-web/Dockerfile --build-arg VITE_OZID_ORIGIN=https://id.example.com . >/dev/null 2>&1; then
    ok "a build without the API address fails" false
  else
    ok "a build without the API address fails" true
  fi
fi

for bad in "" "http://api.example.com" "https://api.example.com/api" "https://*.example.com" "https://api.example.com; script-src *"; do
  if timeout 20 docker run --rm -e API_ORIGIN="$bad" "$IMAGE" nginx -t >/dev/null 2>&1; then
    ok "API_ORIGIN '$bad' keeps the container from starting" false
  else
    ok "API_ORIGIN '$bad' keeps the container from starting" true
  fi
done

cid="$(docker run -d -p 127.0.0.1::80 -e API_ORIGIN=https://api.example.com "$IMAGE")"
base="http://$(docker port "$cid" 80/tcp | head -1)"
for _ in $(seq 1 50); do curl -fsS "$base/healthz" >/dev/null 2>&1 && break; sleep 0.2; done
for path in / /index.html /mailboxes/00000000-0000-4000-8000-000000000001; do
  headers="$(curl -fsSI "$base$path" | tr -d '\r')"
  csp="$(grep -i '^content-security-policy:' <<<"$headers" || true)"
  ok "$path has one policy" test "$(grep -ci '^content-security-policy:' <<<"$headers")" = 1
  ok "$path runs its own scripts only" grep -qF "script-src 'self';" <<<"$csp"
  ok "$path connects to the API only" grep -qF "connect-src https://api.example.com;" <<<"$csp"
  ok "$path cannot be framed" grep -qi '^x-frame-options: DENY' <<<"$headers"
  ok "$path sends no referrer" grep -qi '^referrer-policy: no-referrer' <<<"$headers"
done
ok "the page is not cached" grep -qi '^cache-control: no-store' <<<"$(curl -fsSI "$base/index.html")"
exit "$((failures > 0))"
