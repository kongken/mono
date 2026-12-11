#!/usr/bin/env bash
# Builds the preview airport catalogue for flight (docs/flight/preview.md) from the OFFICIAL, OPEN OurAirports
# airports.csv and records where it came from.
#
#   scripts/flight-preview-catalog.sh [output-dir]        # default ./flight-preview-data
#
# It downloads the CSV (or uses FLIGHT_AIRPORTS_CSV, a local copy of it), runs the repository's importer for the six
# pilot airports (HKG, SZX, CAN, SIN, BKK, TPE) and writes, into the output directory:
#   airports.csv                  the exact input (kept next to the result so the digest below can be re-checked)
#   airports.pilot.json           the catalogue flight loads (mount it read-only, never bake it into an image)
#   airports.pilot.provenance.txt the source, the dates and the SHA-256 of both files
# Nothing here is a credential, and nothing is uploaded anywhere.
#
# Environment:
#   FLIGHT_AIRPORTS_CSV_URL  where to download from (default: the file the OurAirports data page redirects to)
#   FLIGHT_AIRPORTS_CSV      use this local file instead of downloading (offline repeat runs)
#   FLIGHT_RETRIEVED_AT      YYYY-MM-DD the file was fetched (default: today, UTC). With FLIGHT_AIRPORTS_CSV the
#                            date of the original download is not knowable here: pass it, or the run fails
#   FLIGHT_SNAPSHOT_DATE     YYYY-MM-DD the upstream snapshot represents. Unset means "unknown" and the catalogue
#                            says so (the page shows "not provided"); the upstream's Last-Modified header is
#                            recorded in the provenance file but is NOT promoted to a snapshot date
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
out="${1:-./flight-preview-data}"
url="${FLIGHT_AIRPORTS_CSV_URL:-https://ourairports.com/data/airports.csv}"
mkdir -p "$out"
out="$(cd "$out" && pwd)" # absolute: the importer runs from the repository root
csv="$out/airports.csv"
catalog="$out/airports.pilot.json"
prov="$out/airports.pilot.provenance.txt"
headers="$(mktemp)"
trap 'rm -f "$headers"' EXIT

sha() { sha256sum "$1" | cut -d' ' -f1; }

if [[ -n "${FLIGHT_AIRPORTS_CSV:-}" ]]; then
  [[ -n "${FLIGHT_RETRIEVED_AT:-}" ]] || { echo "FLIGHT_RETRIEVED_AT is required with FLIGHT_AIRPORTS_CSV (the date the file was downloaded)" >&2; exit 2; }
  [[ "$FLIGHT_AIRPORTS_CSV" -ef "$csv" ]] || cp "$FLIGHT_AIRPORTS_CSV" "$csv"
  : >"$headers"
  retrieved="$FLIGHT_RETRIEVED_AT"
  how="local copy of the downloaded file (FLIGHT_AIRPORTS_CSV)"
else
  # --fail: an HTTP error must not become a "catalogue" built from an error page.
  curl --fail --silent --show-error --location --max-time 180 --dump-header "$headers" --output "$csv.partial" "$url"
  mv "$csv.partial" "$csv"
  retrieved="${FLIGHT_RETRIEVED_AT:-$(date -u +%F)}"
  how="downloaded from $url"
fi
[[ "$retrieved" =~ ^[0-9]{4}-[0-9]{2}-[0-9]{2}$ ]] || { echo "FLIGHT_RETRIEVED_AT must be YYYY-MM-DD, got '$retrieved'" >&2; exit 2; }

args=(-input "$csv" -output "$catalog" -retrieved-at "$retrieved")
if [[ -n "${FLIGHT_SNAPSHOT_DATE:-}" ]]; then
  [[ "$FLIGHT_SNAPSHOT_DATE" =~ ^[0-9]{4}-[0-9]{2}-[0-9]{2}$ ]] || { echo "FLIGHT_SNAPSHOT_DATE must be YYYY-MM-DD" >&2; exit 2; }
  args+=(-snapshot-date "$FLIGHT_SNAPSHOT_DATE")
fi
(cd "$root" && go run ./cmd/flight-import-airports "${args[@]}")

header() { grep -i "^$1:" "$headers" | tail -n1 | cut -d' ' -f2- | tr -d '\r' || true; }
{
  echo "OurAirports airports.csv -> flight pilot catalogue"
  echo "source:             $how"
  echo "retrieved_at:       $retrieved"
  echo "snapshot_date:      ${FLIGHT_SNAPSHOT_DATE:-unknown (not set)}"
  echo "last-modified:      $(header last-modified)   (informational; not a snapshot date)"
  echo "etag:               $(header etag)"
  echo "airports.csv sha256:        $(sha "$csv")"
  echo "airports.pilot.json sha256: $(sha "$catalog")"
  echo "importer:           go run ./cmd/flight-import-airports ${args[*]}"
  echo "repository commit:  $(git -C "$root" rev-parse HEAD 2>/dev/null || echo unknown)"
} >"$prov"
cat "$prov"
