#!/usr/bin/env bash
# Builds the preview airport catalogue for flight (docs/flight/preview.md) from the OFFICIAL, OPEN OurAirports
# airports.csv and records where it came from.
#
#   scripts/flight-preview-catalog.sh [snapshot-dir]    # default ./flight-preview-data/<UTC timestamp>
#
# It downloads the CSV (or uses FLIGHT_AIRPORTS_CSV, a local copy of it), runs the repository's importer for the six
# pilot airports (HKG, SZX, CAN, SIN, BKK, TPE) and publishes three files together, as ONE snapshot directory:
#   airports.csv                  the exact input (kept next to the result so the digest below can be re-checked)
#   airports.pilot.json           the catalogue flight loads (mount it read-only, never bake it into an image)
#   airports.pilot.provenance.txt the source, the dates and the SHA-256 of both files
# Nothing here is a credential, and nothing is uploaded anywhere.
#
# A snapshot is never overwritten. Everything is produced in a staging directory next to the target and moved into
# place with a single rename only after the importer succeeded and the three files agree with each other, so:
#   - a failed run leaves no snapshot behind and leaves every earlier snapshot byte for byte as it was;
#   - the target must not exist yet (or be an empty directory); a second run needs a new directory.
# Keep one directory per snapshot; the previous verified one is the rollback target (docs/flight/preview.md).
#
# Environment:
#   FLIGHT_AIRPORTS_CSV_URL  where to download from (default: the file the OurAirports data page redirects to)
#   FLIGHT_AIRPORTS_CSV      use this local file instead of downloading (offline repeat runs; it is copied, never
#                            modified)
#   FLIGHT_RETRIEVED_AT      YYYY-MM-DD the file was fetched (default: today, UTC). With FLIGHT_AIRPORTS_CSV the
#                            date of the original download is not knowable here: pass it, or the run fails
#   FLIGHT_SNAPSHOT_DATE     YYYY-MM-DD the upstream snapshot represents. Unset means "unknown" and the catalogue
#                            says so (the page shows "not provided"); the upstream's Last-Modified header is
#                            recorded in the provenance file but is NOT promoted to a snapshot date
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
out="${1:-./flight-preview-data/$(date -u +%Y%m%dT%H%M%SZ)}"
url="${FLIGHT_AIRPORTS_CSV_URL:-https://ourairports.com/data/airports.csv}"

# The target is a directory that does not exist (or is empty): an existing snapshot is never touched.
if [[ -e "$out" ]]; then
  if [[ ! -d "$out" || -n "$(ls -A "$out")" ]]; then
    echo "refusing to write into $out: it already exists and is not an empty directory." >&2
    echo "A snapshot is never overwritten; give this run a new directory (the earlier one is your rollback target)." >&2
    exit 2
  fi
  rmdir "$out"
fi
parent="$(dirname "$out")"
mkdir -p "$parent"
out="$(cd "$parent" && pwd)/$(basename "$out")" # absolute: the importer runs from the repository root
stage="$(mktemp -d "$out.staging.XXXXXX")"
headers="$stage/.headers"
cleanup() { rm -rf "$stage"; } # after a successful publish "$stage" no longer exists
trap cleanup EXIT

csv="$stage/airports.csv"
catalog="$stage/airports.pilot.json"
prov="$stage/airports.pilot.provenance.txt"
sha() { sha256sum "$1" | cut -d' ' -f1; }

if [[ -n "${FLIGHT_AIRPORTS_CSV:-}" ]]; then
  [[ -n "${FLIGHT_RETRIEVED_AT:-}" ]] || { echo "FLIGHT_RETRIEVED_AT is required with FLIGHT_AIRPORTS_CSV (the date the file was downloaded)" >&2; exit 2; }
  cp "$FLIGHT_AIRPORTS_CSV" "$csv"
  : >"$headers"
  retrieved="$FLIGHT_RETRIEVED_AT"
  how="local copy of the downloaded file (FLIGHT_AIRPORTS_CSV)"
else
  # --fail: an HTTP error must not become a "catalogue" built from an error page.
  curl --fail --silent --show-error --location --max-time 180 --dump-header "$headers" --output "$csv" "$url"
  retrieved="${FLIGHT_RETRIEVED_AT:-$(date -u +%F)}"
  how="downloaded from $url"
fi
[[ "$retrieved" =~ ^[0-9]{4}-[0-9]{2}-[0-9]{2}$ ]] || { echo "FLIGHT_RETRIEVED_AT must be YYYY-MM-DD, got '$retrieved'" >&2; exit 2; }

opts=(-retrieved-at "$retrieved")
if [[ -n "${FLIGHT_SNAPSHOT_DATE:-}" ]]; then
  [[ "$FLIGHT_SNAPSHOT_DATE" =~ ^[0-9]{4}-[0-9]{2}-[0-9]{2}$ ]] || { echo "FLIGHT_SNAPSHOT_DATE must be YYYY-MM-DD" >&2; exit 2; }
  opts+=(-snapshot-date "$FLIGHT_SNAPSHOT_DATE")
fi
# The importer is not changed: it validates the input and writes the JSON only on success.
(cd "$root" && go run ./cmd/flight-import-airports -input "$csv" -output "$catalog" "${opts[@]}")

header() { grep -i "^$1:" "$headers" | tail -n1 | cut -d' ' -f2- | tr -d '\r' || true; }
csv_sha="$(sha "$csv")"
{
  echo "OurAirports airports.csv -> flight pilot catalogue"
  echo "source:             $how"
  echo "retrieved_at:       $retrieved"
  echo "snapshot_date:      ${FLIGHT_SNAPSHOT_DATE:-unknown (not set)}"
  echo "last-modified:      $(header last-modified)   (informational; not a snapshot date)"
  echo "etag:               $(header etag)"
  echo "airports.csv sha256:        $csv_sha"
  echo "airports.pilot.json sha256: $(sha "$catalog")"
  echo "importer:           go run ./cmd/flight-import-airports -input airports.csv -output airports.pilot.json ${opts[*]}"
  echo "repository commit:  $(git -C "$root" rev-parse HEAD 2>/dev/null || echo unknown)"
} >"$prov"

# The three files must agree before anything is published: the importer's recorded input digest is the CSV's.
grep -q "\"input_sha256\": \"$csv_sha\"" "$catalog" || { echo "the catalogue does not record the digest of airports.csv; nothing was published" >&2; exit 1; }
rm -f "$headers"
chmod 0755 "$stage"
mv "$stage" "$out" # one rename: the snapshot appears whole or not at all
cat "$out/airports.pilot.provenance.txt"
echo "snapshot: $out"
