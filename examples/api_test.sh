#!/bin/sh
set -eu

root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
work=$(mktemp -d "$root/.disclosure-test.api.XXXXXX")
trap 'rm -r -- "$work"' EXIT HUP INT TERM
mkdir -p "$work/bin"
cat >"$work/bin/curl" <<'EOF'
#!/bin/sh
printf '%s\n' "$*" >"$CURL_CAPTURE"
exit 99
EOF
chmod +x "$work/bin/curl"

while IFS= read -r bad; do
  [ -n "$bad" ] || continue
  : >"$work/called"
  set +e
  PATH="$work/bin:$PATH" CURL_CAPTURE="$work/called" "$root/examples/api.sh" "$bad" >"$work/output" 2>&1
  status=$?
  set -e
  if [ "$status" -ne 2 ]; then
    echo "invalid client URL reached an unexpected exit status" >&2
    exit 1
  fi
  if [ -s "$work/called" ]; then
    echo "invalid client URL reached curl" >&2
    exit 1
  fi
done <<'EOF'
http://localhost:8080@external.example
http://127.0.0.1:8080@external.example
http://localhost:8080/path
http://localhost:8080?query=yes
http://localhost:8080#fragment
http://localhost:not-a-port
http://localhost:0
http://localhost:65536
https://localhost:8080
http://external.example:8080
EOF

echo "example client URL validation tests passed"
