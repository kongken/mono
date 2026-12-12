#!/usr/bin/env bash
# The repeatable end-to-end acceptance of the flight airport-lookup preview (docs/flight/preview.md):
#
#   scripts/flight-preview-acceptance.sh [snapshot-dir]   # must not exist yet; default flight-preview-data/<UTC timestamp>
#
# 1. builds the pilot catalogue from the official, open OurAirports airports.csv (scripts/flight-preview-catalog.sh;
#    set FLIGHT_AIRPORTS_CSV and FLIGHT_RETRIEVED_AT to repeat it offline from a kept copy), and
# 2. runs TestFlightPreviewAcceptance: the real flight binary on that catalogue, the real BFF with the preview
#    overlay's settings, and the page in a real Chromium, anonymously, on the reserved example names.
#
# Needs go, node with the workspace dependencies (npm ci) and Playwright's Chromium
# (npx playwright install --with-deps chromium). It needs network access only for step 1's download. It changes
# nothing outside the repository checkout and the catalogue directory: no DNS, Cloudflare, bucket or secret.
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
dir="${1:-$root/flight-preview-data/$(date -u +%Y%m%dT%H%M%SZ)}" # a new directory per run: snapshots are never overwritten

"$root/scripts/flight-preview-catalog.sh" "$dir"

cd "$root"
log="$(mktemp)"
trap 'rm -f "$log"' EXIT
set +e
FLIGHT_PREVIEW_E2E=1 FLIGHT_PREVIEW_CATALOG="$dir/airports.pilot.json" \
  go test ./internal/e2e -run '^TestFlightPreviewAcceptance$' -count=1 -v 2>&1 | tee "$log"
status=${PIPESTATUS[0]}
set -e
[[ $status -eq 0 ]] || exit "$status"

# The run itself is the evidence: it must report PASS and nothing skipped, failed or flaky (a retried pass or a
# skipped scenario is not a pass).
grep -q -- "--- PASS: TestFlightPreviewAcceptance " "$log"
if grep -q -- "--- SKIP" "$log"; then echo "a skipped scenario is not evidence" >&2; exit 1; fi
grep -Eq "[0-9]+ passed" "$log"
if grep -Eq "[0-9]+ (failed|skipped|flaky|interrupted|did not run)" "$log"; then echo "the browser report is not all green" >&2; exit 1; fi
echo "flight preview acceptance: PASS (catalogue: $dir/airports.pilot.json)"
