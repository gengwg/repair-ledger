# Slack Case Card — proposed design

**Status:** Implemented following human approval
**Date:** 7 December 2026

## Intent

Give operators a structured, refreshable repair-case card in Slack without
making Slack another system of record. The useful pattern is a compact case
summary with stable identity, ownership, work state and controls. Repair Ledger
remains authoritative for the case and its lifecycle.

This is a clean-room, same-host integration demo. No private chat text,
organization, workspace, channel, person, node, ticket or asset identity may
enter the public repository. Repository disclosure rules do not authorize
exporting real operational data to Slack; that needs a separate deployment,
authorization and privacy review.

## Goals

- Add an optional Slack companion to Repair Ledger.
- Post one case by ID as a structured card in one configured Slack channel.
- Show the case revision and ledger update time so the card is explicitly a
  snapshot, not live state.
- Let an allowed user refresh that card from the current ledger record.
- Preserve the existing API, browser, domain rules and loopback-only server.
- Require no public Slack callback endpoint and no Slack history-read scope.
- Test all behavior with synthetic data and a fake Slack adapter in CI.

## Non-goals and anti-goals

- No change to GPU Incident Workbench. Its validated JSON bundle is deliberately
  the integration boundary, and it has no repair lifecycle or persistent writes.
- No automatic mirroring, polling, watch endpoint or two-way synchronization.
- No Slack create/edit/close controls in this slice. A later write-control design
  must cover durable idempotency, actor attribution and revision conflicts.
- No cordon, drain, reboot, reset, provisioning or other infrastructure action.
- No ticket-state synchronization or claim that an external status proves health.
- No diagnostic logs, secrets, full chat history or new persistent Slack data.
- No production multi-tenant authorization claim. Allowed users can request every
  case available through the configured ledger; there are no per-case ACLs.
- No off-host companion. Moving it away from the loopback API requires a
  different authenticated API design.
- No generic chat-provider abstraction. Slack is the only concrete chat adapter;
  a second adapter can justify a broader seam later.

## Approaches

### 1. Repair Ledger companion command — chosen

Add `cmd/repair-ledger-slack` beside the existing server. It connects to Slack
with Socket Mode and calls the existing loopback JSON API. This keeps Slack out
of the authoritative domain and web process while reusing its case semantics.
The existing server needs no new route or schema.

### 2. GPU Incident Workbench integration — rejected

The workbench is intentionally read-only, has no external integrations and owns
incident evidence rather than repair state. A repair card would mix two models
and weaken that project's explicit limitations.

### 3. Separate integration repository — rejected for this slice

A separate repository would keep Repair Ledger completely integration-free, but
adds a second module, release and test setup for one small client. Extract it
later if the adapter acquires an independent release cadence or more providers.

## Architecture and causal map

```text
Slack slash command or Refresh
              |
       authenticated Socket Mode
              |
       cmd/repair-ledger-slack
       |      |                 |
       |      |                 +--> Slack chat.postMessage / chat.update /
       |      |                      chat.postEphemeral
       |      +--> acknowledge + bounded queue (16) + one worker
       |      +--> bounded in-memory envelope deduplication
       +--> GET /v1/cases/{id} on loopback, redirects disabled
                         |
                  existing Go HTTP API
                         |
                       SQLite

No path leads from Slack to infrastructure, ticket systems or ledger writes.
A web edit changes only SQLite; an already-posted card remains stale until a
user presses Refresh. A ledger failure or older revision issues no update. A
Slack timeout has an unknown outcome: Slack may already have applied the update.
```

Run exactly one companion process. Its receiver acknowledges an actionable
Socket Mode envelope immediately and enqueues work without starting a goroutine
per event. A 16-item queue feeds one worker with ten-second request deadlines;
a full queue returns a generic busy response where possible and never becomes an
unbounded backlog. One worker preserves refresh order and naturally limits
ledger/Slack concurrency. Card Web API calls on the configured channel are paced
to at most one per second.

A bounded, process-local envelope-ID cache suppresses immediate retries.
Delivery is not claimed to be exactly once: a restart or lost acknowledgement
can still produce a duplicate initial card. An ambiguous `chat.postMessage`
timeout is not automatically retried. There is no custom retry loop in this
slice; Socket Mode reconnection belongs to the pinned SDK, and Slack `429`
responses are surfaced without immediate retry.

## Slack experience

`/repair-ledger <case-uuid>` posts:

```text
Repair case: Intermittent accelerator errors on two nodes
Phase: provider engaged    Blocked on: provider
Site: example-site-a       Provider: example-vendor
Owner: example-owner       Next action owner: example-coordinator
Next action: Confirm replacement coverage for both nodes
Next action due: <RFC3339>
Requested work: Replace the affected accelerators and verify both nodes
Completed work: Not recorded
Verification: pending      Return to service: pending

Case: <uuid>
Ledger revision: 1 · ledger updated: <RFC3339> · snapshot fetched: <RFC3339>
[Refresh]
```

The ledger client decodes a narrow `CaseSnapshot` DTO containing only the fields
needed for this card: ID, summary, site, contracting provider, owner, phase,
blocked party, next action/owner/due time, requested/completed work,
verification/return state, revision and update time. Unknown JSON fields are
ignored. Assets, component identities, external references, raw ticket status,
descriptions and events are not decoded into the Slack rendering path.

Long values are truncated by Unicode code point. Slack markup is escaped and
user text cannot create mentions. The notification fallback text contains only
the summary and case ID.

The Refresh action value contains both case ID and displayed revision. Refresh
re-reads the case and calls `chat.update` only when the returned revision is at
least the displayed revision. An older response or ledger failure issues no
update and preserves the card. A Slack post/update failure is reported as an
unknown outcome because the request may already have been applied; it is never
blindly retried. The user can check the card and explicitly Refresh again.
Invalid commands and unknown IDs from allowed users receive generic ephemeral
errors in the configured channel. Wrong-team, wrong-channel or disallowed-user
events are silently acknowledged with a category-only log and no Slack response.
The bot never posts outside the configured channel, and rejected contexts consume
no worker or dedupe capacity. Internal error details stay out of Slack and
payloads or secrets stay out of logs.

## Interfaces and configuration

Environment variables:

- `SLACK_BOT_TOKEN`: bot token; required, never accepted as a flag or logged.
- `SLACK_APP_TOKEN`: app-level token; required, never accepted as a flag or logged.

Flags:

- `-ledger-url`: default `http://127.0.0.1:8080`; HTTP loopback only, with no
  credentials, query or fragment.
- `-team-id`: exactly one Slack workspace/team ID; required.
- `-channel-id`: exactly one Slack channel ID; required.
- `-allowed-users`: comma-separated Slack user IDs; at least one required.

Both commands and interactions must match the configured team, channel and an
allowed user. Validate exact command, block and action IDs, canonical case UUID,
and the original message channel/timestamp before any update. Post only to the
validated configured channel. A UUID or action value is never proof of
authorization.

The allowlist restricts invocation, not readership: **every member of the
channel can read a posted card.** The configured channel's membership must be
the authorized audience for all fields the companion can post. Ephemeral cards
are not used because they require a different refresh flow.

Slack authenticates the Socket Mode connection; there is no public HTTP endpoint
requiring request-signature verification. The bot token needs only `chat:write`
and `commands`; the app-level token needs `connections:write`. There is
deliberately no channel-history, user-profile or workspace-search scope.

The companion consumes only `GET /v1/cases/{id}`. It uses Slack
`chat.postMessage` for a new card, `chat.update` for Refresh and
`chat.postEphemeral` for errors. Web API calls use context deadlines. Redirects
are disabled for ledger requests.

Before credentials are used, add `.env*` ignore rules with a placeholder-only
example exception and extend the disclosure scanner and its tests to recognize
`xapp-` app-level tokens as well as the existing `xox…` family.

## Dependency decision

Pin `github.com/slack-go/slack` v0.36.0 and its Socket Mode package. Its current
transitive WebSocket implementation is Gorilla WebSocket. Debug payload logging
stays disabled. The dependency and lockfile diff require review before the
change lands.

## Threat model and data boundary

- **Spoofing:** accept commands only over the authenticated Socket Mode client,
  then enforce team, channel and user allowlists on every command and interaction.
- **Disclosure:** decode and post only the narrow card DTO to the configured
  channel; never log tokens, response URLs, message payloads or full case records.
- **Markup injection:** escape Slack text and disable mention expansion/unfurls.
- **Denial of service:** require exact command syntax, cap rendered values, bound
  API response size and Socket Mode frames, use deadlines, pace card calls and
  use a bounded queue with one worker.
- **Stale evidence:** display revision and timestamps; reject an older refresh;
  ledger failures preserve the old snapshot. Slack failures have an explicitly
  unknown outcome and rely on a later explicit Refresh, not a hidden retry.
- **Authorization limitation:** team/channel/user allowlisting is not per-case
  ACL or production authentication for the web server. Channel membership is
  the readership boundary. Real operational data needs separate approval.

Runtime case data crosses from the same-host ledger to Slack only when an
allowed user requests a card. Repository examples and tests remain visibly
synthetic.

## Verification

1. Unit tests for command parsing, team/channel/user configuration, text
   escaping, truncation and snapshot labels.
2. Integration tests using the real ledger handler with temporary SQLite and a
   fake Slack adapter: initial card, refresh after web edit, older revision,
   unknown ID, malformed/oversized/wrong-case response, ledger failure,
   ambiguous Slack post/update outcome, disallowed team/actor/channel with no
   cross-channel error post, duplicate envelope and bounded-queue behavior.
3. Adapter tests for disabled redirects, mention expansion and unfurls, card
   pacing and Slack `429`/ambiguous-post behavior without a live workspace.
4. Disclosure scanner tests proving `xapp-` and `xox…` fixtures are rejected
   without echoing the fixture values, plus `.env*` ignore checks.
5. Race-enabled tests and a build of both commands; existing browser, API, race
   and disclosure suites remain green.
6. An opt-in live smoke test in a Slack test workspace uses only synthetic seed
   data: post, refresh after edit, reject another team/channel/user, restart and
   reconnect. No live workspace setup or credentials are part of CI.
7. Documentation shows least-privilege app setup and explicitly retains the
   same-host, channel-readership, snapshot, authorization and delivery
   limitations.

## Later write controls, if separately approved

Start with next-action/blocking-party edits, not closure. A Slack modal should
carry the case ID and displayed revision, then use the existing full editable
representation with `If-Match`; a conflict requires explicit refresh and is
never silently retried. Before implementation, add a durable operation contract
so Socket Mode retries cannot leave an applied-but-reported-failed action. That
contract, real actor mapping and the desired authorization model are a separate
design, not hidden work in this card MVP.
