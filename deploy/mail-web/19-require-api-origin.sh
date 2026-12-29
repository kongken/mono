#!/bin/sh
# Runs before the Nginx image's own template step, so a bad value never reaches the generated
# configuration. API_ORIGIN goes into the Content-Security-Policy: a wildcard or path would widen
# what the page may connect to, and plain http would let the session be intercepted.
set -eu
case "${API_ORIGIN:-}" in
  https://*[!/]) ;;
  *) echo "mail-web: API_ORIGIN must be the BFF's https origin, for example https://api.example.com" >&2; exit 1 ;;
esac
case "${API_ORIGIN#https://}" in
  */*|*\**|*\;*|*\ *|*\"*|*\'*|*\\*) echo "mail-web: API_ORIGIN must be an origin only (no path, wildcard or spaces)" >&2; exit 1 ;;
esac
