#!/bin/sh
set -eu

root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
work=$(mktemp -d "$root/.disclosure-test.XXXXXX")
trap 'rm -r -- "$work"' EXIT HUP INT TERM

prepare_case() {
  destination=$1
  mkdir -p "$destination"
  (cd "$root" && git ls-files -co --exclude-standard -z | tar --null -T - -cf -) | tar -xf - -C "$destination"
  git -C "$destination" init -q
  (cd "$root" && git ls-files -co --exclude-standard -z) | git -C "$destination" add --pathspec-from-file=- --pathspec-file-nul
}

expect_clean() {
  prepare_case "$work/clean"
  if ! (cd "$work/clean" && scripts/check-disclosure.sh) >"$work/clean.out" 2>&1; then
    echo "clean disclosure fixture failed" >&2
    exit 1
  fi
}

expect_rejected_without_leak() {
  name=$1
  secret=$2
  if (cd "$work/$name" && scripts/check-disclosure.sh) >"$work/$name.out" 2>&1; then
    echo "$name fixture was not rejected" >&2
    exit 1
  fi
  if grep -F -q -- "$secret" "$work/$name.out"; then
    echo "$name scanner leaked its fixture value" >&2
    exit 1
  fi
}

expect_clean

fake_url="https:""//operations.invalid/case"
prepare_case "$work/url"
printf '%s\n' "$fake_url" >"$work/url/bad.txt"
git -C "$work/url" add bad.txt
expect_rejected_without_leak url "$fake_url"

fake_token="AKIA""1234567890ABCDEF"
prepare_case "$work/token"
printf '%s\n' "$fake_token" >"$work/token/bad.txt"
git -C "$work/token" add bad.txt
expect_rejected_without_leak token "$fake_token"

fake_slack_bot_token="xoxb-""1234567890-test"
prepare_case "$work/slack-bot-token"
printf '%s\n' "$fake_slack_bot_token" >"$work/slack-bot-token/bad.txt"
git -C "$work/slack-bot-token" add bad.txt
expect_rejected_without_leak slack-bot-token "$fake_slack_bot_token"

fake_slack_app_token="xapp-""1234567890-test"
prepare_case "$work/slack-app-token"
printf '%s\n' "$fake_slack_app_token" >"$work/slack-app-token/bad.txt"
git -C "$work/slack-app-token" add bad.txt
expect_rejected_without_leak slack-app-token "$fake_slack_app_token"

if ! git -C "$work/clean" check-ignore -q .env; then
  echo ".env is not ignored" >&2
  exit 1
fi
if ! git -C "$work/clean" check-ignore -q .env.local; then
  echo ".env.local is not ignored" >&2
  exit 1
fi
if git -C "$work/clean" check-ignore -q .env.example; then
  echo ".env.example must remain tracked" >&2
  exit 1
fi

fake_key="-----BEGIN ""PRIVATE KEY-----"
prepare_case "$work/key"
printf '%s\n' "$fake_key" >"$work/key/bad.txt"
git -C "$work/key" add bad.txt
expect_rejected_without_leak key "$fake_key"

fake_private_term="synthetic-private-term"
printf '%s\n' "$fake_private_term" >"$work/denylist"
prepare_case "$work/denied"
printf '%s\n' "$fake_private_term" >"$work/denied/bad.txt"
git -C "$work/denied" add bad.txt
if (cd "$work/denied" && DISCLOSURE_DENYLIST="$work/denylist" scripts/check-disclosure.sh) >"$work/denied.out" 2>&1; then
  echo "denylist fixture was not rejected" >&2
  exit 1
fi
if grep -F -q -- "$fake_private_term" "$work/denied.out"; then
  echo "denylist scanner leaked its fixture value" >&2
  exit 1
fi

echo "disclosure scanner behavior tests passed"
