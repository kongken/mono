#!/usr/bin/env bash
# Runs one part of a Go package's tests under the race detector, so that CI can run a long package as several jobs:
#
#   scripts/go-test-shard.sh ./internal/e2e 1 3    # the first of three parts
#
# The tests of one package run one after another, so a package that takes minutes is not helped by more cores. The
# parts are dealt out from the list the compiled test binary gives (every third test, starting with the first), so a
# new test is in exactly one part without being registered anywhere. A part passes only when each of its tests
# reported a result. The slowest ones are listed at the end, to see when the parts drift apart.
set -euo pipefail

package=${1:?usage: go-test-shard.sh <package> <part> <parts>} part=${2:?part} parts=${3:?parts}
[[ $part =~ ^[1-9][0-9]*$ && $parts =~ ^[1-9][0-9]*$ && $part -le $parts ]] || { echo "part $part of $parts is not a part" >&2; exit 2; }

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
dir=$(go list -f '{{.Dir}}' "$package")
go test -race -c -o "$work/tests" "$package"
cd "$dir" # where `go test` runs a package's tests

"$work/tests" -test.list '.*' | grep -E '^(Test|Example|Fuzz)' >"$work/all"
awk -v part="$part" -v parts="$parts" '(NR - 1) % parts == part - 1' "$work/all" >"$work/mine"
mine=$(wc -l <"$work/mine")
echo "part $part of $parts: $((mine)) of $(($(wc -l <"$work/all"))) tests of $package"
((mine > 0)) || { echo "this part has no tests: use fewer parts" >&2; exit 1; }

# The flags `go test` itself passes: its timeout (here for a part) and a panic for an os.Exit(0) inside a test.
status=0
"$work/tests" -test.v -test.paniconexit0 -test.timeout 15m -test.run "^($(paste -sd '|' "$work/mine"))\$" 2>&1 | tee "$work/log" || status=$?

sed -nE 's/^--- (PASS|SKIP|FAIL): ([^ ]+) \(([0-9.]+)s\)$/\3 \1 \2/p' "$work/log" >"$work/results"
echo "---- slowest of part $part (seconds) ----"
sort -rn "$work/results" | sed -n 1,10p
if ((status)); then
	echo "---- failed in part $part ----"
	grep -E '^ *--- FAIL: |^panic: ' "$work/log" || echo "the test binary exited with $status"
	exit "$status"
fi
missing=$(comm -23 <(sort "$work/mine") <(cut -d' ' -f3 "$work/results" | sort))
[[ -z $missing ]] || { echo "no result from: $missing" >&2; exit 1; }
