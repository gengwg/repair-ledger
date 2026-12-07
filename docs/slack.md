# Slack case cards

Repair Ledger includes an optional, read-only Slack companion. It posts a
structured snapshot of one case and refreshes it on request. The ledger remains
the only system of record.

This is a same-host demo integration. Do not use it with real operational data
without a separate deployment, authorization and privacy review.

## What the companion does

`/repair-ledger <case-uuid>` posts the case summary, site, provider, ownership,
next action, requested/completed work, verification and return-to-service state,
revision, ledger update time and snapshot fetch time. **Refresh** reads the case
again and updates the original bot message.

The companion deliberately does not read or post assets, component identities,
external ticket references, descriptions, raw ticket status or event history. It
has no automatic synchronization, polling, lifecycle controls, ticket-state
synchronization or infrastructure actions.

## Slack app setup

Use a Slack test workspace and synthetic ledger data.

1. Create a Slack app and enable Socket Mode. Socket Mode uses an outbound
   connection, so no public HTTP Request URL is needed.
2. Add only these bot scopes: `chat:write` and `commands`.
3. Create the slash command `/repair-ledger` and enable interactivity. Socket
   Mode carries both commands and button interactions.
4. Create an app-level token with only `connections:write`.
5. Install the app through Slack's OAuth flow. A person should review and approve
   the requested permissions.
6. Invite the bot to the one configured channel.

Do not add channel-history, user-profile or workspace-search scopes. See Slack's
[Socket Mode](https://docs.slack.dev/apis/events-api/using-socket-mode/) and
[chat.update](https://docs.slack.dev/reference/methods/chat.update) references.

## Run locally

Start the existing server and companion on the same host. The server uses the
bundled synthetic seed unless `-seed ''` is supplied.

```sh
go run ./cmd/repair-ledger -db repair-ledger.db
```

In another terminal, provide tokens through the environment. Do not pass them as
flags or write them to tracked files. `.env` and `.env.*` are ignored;
`.env.example` contains empty names only.

```sh
export SLACK_BOT_TOKEN='<bot-token>'
export SLACK_APP_TOKEN='<app-level-token>'

go run ./cmd/repair-ledger-slack \
  -team-id '<team-id>' \
  -channel-id '<channel-id>' \
  -allowed-users '<user-id>,<another-user-id>'
```

`-ledger-url` defaults to `http://127.0.0.1:8080`. Only HTTP loopback origins
are accepted, and redirects are disabled. Copy a case UUID from the web UI, then
run `/repair-ledger <case-uuid>` in the configured channel.

Run exactly one companion process. It acknowledges actionable envelopes, uses a
16-item queue and one worker, paces card calls to one per second, and suppresses
duplicate envelope IDs with a one-hour, 4096-entry in-memory cache. Delivery is
not exactly once; a restart or lost acknowledgement can duplicate an initial
card.

## Authorization and readership

Every command and interaction must match the configured team, channel and an
allowed user. Wrong-team, wrong-channel or disallowed-user events are
acknowledged without any Slack response and consume no worker or dedupe
capacity.

The allowlist restricts invocation, not readership: **every channel member can
read a posted card.** Choose a channel whose membership is the authorized
audience for every field the companion can post. This is not per-case ACL or
production authentication for the web server.

## Snapshot and failure semantics

A card is a snapshot, not live state. Refresh carries the displayed revision and
will not overwrite it with an older ledger response. A failed ledger read leaves
the card untouched and produces a generic ephemeral error.

A Slack post/update timeout has an **unknown outcome**: Slack may already have
applied it. The companion does not blindly retry. Check the card and explicitly
Refresh again. A `429` response is also not immediately retried.

The notification text and blocks escape Slack markup, disable mention expansion
and unfurls, and cap long values. Logs contain event categories, not tokens,
response URLs, message payloads or full case records.

## Live smoke checklist

Use only synthetic seed data and a test workspace:

1. Post a case and compare its fields and revision with the web UI.
2. Edit the case in the web UI and verify Refresh updates the card.
3. Verify another channel and a disallowed user receive no case data.
4. Stop the ledger and verify Refresh preserves the existing card and reports an
   error.
5. Verify Socket Mode reconnects and SIGTERM stops the companion cleanly.

Automated tests use the real ledger handler, temporary SQLite, fake Slack
adapters and a fake Slack HTTP endpoint. They do not need Slack credentials.
