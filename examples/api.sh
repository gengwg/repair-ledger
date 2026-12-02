#!/bin/sh
set -eu

base="${1:-http://127.0.0.1:8080}"
reject() {
  echo "examples/api.sh only targets an exact loopback HTTP origin with a numeric port" >&2
  exit 2
}

case "$base" in
  http://127.0.0.1:*|http://localhost:*) ;;
  *) reject ;;
esac
authority=${base#http://}
case "$authority" in
  *@*|*/*|*\?*|*\#*|*:*:*) reject ;;
esac
host=${authority%:*}
port=${authority##*:}
case "$host" in
  127.0.0.1|localhost) ;;
  *) reject ;;
esac
case "$port" in
  ''|*[!0-9]*) reject ;;
esac
[ "$port" -ge 1 ] && [ "$port" -le 65535 ] || reject

curl --connect-timeout 3 --max-time 20 --fail-with-body --silent --show-error \
  -H 'Content-Type: application/json' \
  -H 'X-Demo-Actor: example-api-user' \
  -H 'Idempotency-Key: example-api-create-001' \
  --data-binary @examples/create.json \
  "$base/v1/cases"

curl --connect-timeout 3 --max-time 20 --fail-with-body --silent --show-error \
  "$base/v1/cases?view=active&owner=example-api-user"
