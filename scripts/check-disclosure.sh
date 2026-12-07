#!/bin/sh
set -eu

script_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
root=$(git -C "$script_dir/.." rev-parse --show-toplevel)
cd "$root"

status=0
commit_text=$(git log --format=%B 2>/dev/null || true)

scan_pattern() {
  pattern=$1
  label=$2
  if git grep -I -q -E -e "$pattern" -- . || printf '%s\n' "$commit_text" | grep -q -E -- "$pattern"; then
    echo "disclosure: $label pattern matched; value suppressed" >&2
    status=1
  fi
}

scan_pattern '-----BEGIN ([A-Z]+ )?PRIVATE KEY-----' 'private-key'
scan_pattern 'gh[pousr]_[A-Za-z0-9_]{20,}' 'github-token'
scan_pattern 'github_pat_[A-Za-z0-9_]{20,}' 'github-token'
scan_pattern 'glpat-[A-Za-z0-9_-]{20,}' 'gitlab-token'
scan_pattern 'AKIA[0-9A-Z]{16}' 'aws-access-key'
scan_pattern 'xox[baprs]-[A-Za-z0-9-]{10,}' 'slack-token'
scan_pattern 'xapp-[A-Za-z0-9-]{10,}' 'slack-token'
scan_pattern 'AIza[0-9A-Za-z_-]{35}' 'api-key'
scan_pattern 'sk-[A-Za-z0-9]{20,}' 'api-key'

urls=$(
  {
    git grep -I -h -E -e 'https?://' -- . || true
    printf '%s\n' "$commit_text"
  } | grep -oE 'https?://[^[:space:]<>"`)]+' | sed -E 's/[),.;}]+$//' | sed -E "s/'+$//" | tr '|' '\n' | sort -u || true
)

while IFS= read -r url; do
  [ -n "$url" ] || continue
  remainder=${url#*://}
  authority=${remainder%%[/?#]*}
  [ -n "$authority" ] || continue
  hostport=${authority##*@}
  case "$hostport" in
    \[*\]*) host=${hostport%%]*}; host=${host#\[} ;;
    *) host=${hostport%%:*} ;;
  esac
  host=$(printf '%s' "$host" | tr '[:upper:]' '[:lower:]')
  case "$host" in
    example|*.example|example.com|*.example.com|example.net|*.example.net|example.org|*.example.org|localhost|127.0.0.1|::1) continue ;;
  esac
  if grep -F -x -q -- "$url" "$root/scripts/allowed-public-urls.txt"; then
    continue
  fi
  echo "disclosure: non-example URL is not in the reviewed public-source allowlist; URL suppressed" >&2
  status=1
done <<EOF
$urls
EOF

if [ -n "${DISCLOSURE_DENYLIST:-}" ]; then
  if [ ! -f "$DISCLOSURE_DENYLIST" ]; then
    echo "disclosure: local denylist is not a readable file" >&2
    exit 2
  fi
  while IFS= read -r term || [ -n "$term" ]; do
    [ -n "$term" ] || continue
    if git grep -I -q -F -e "$term" -- . || printf '%s\n' "$commit_text" | grep -F -q -- "$term" || git ls-files | grep -F -q -- "$term"; then
      echo "disclosure: caller-supplied private term matched; term suppressed" >&2
      status=1
    fi
  done <"$DISCLOSURE_DENYLIST"
fi

if [ "$status" -ne 0 ]; then
  echo "disclosure scan failed" >&2
  exit 1
fi

echo "disclosure scan passed"
