#!/bin/sh
set -eu

base="${1:-http://127.0.0.1:8080}"
case "$base" in
  http://127.0.0.1:*|http://localhost:*) ;;
  *) echo "examples/api.sh only targets a loopback demo server" >&2; exit 2 ;;
esac

curl --connect-timeout 3 --max-time 20 --fail-with-body --silent --show-error \
  -H 'Content-Type: application/json' \
  -H 'X-Demo-Actor: example-api-user' \
  -H 'Idempotency-Key: example-api-create-001' \
  --data-binary @examples/create.json \
  "$base/v1/cases"

curl --connect-timeout 3 --max-time 20 --fail-with-body --silent --show-error \
  "$base/v1/cases?view=active&owner=example-api-user"
