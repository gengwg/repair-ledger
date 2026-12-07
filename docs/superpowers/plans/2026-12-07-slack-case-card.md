# Slack Case Card Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add an optional Slack companion that posts and refreshes structured Repair Ledger case snapshots without changing the authoritative case API or lifecycle.

**Architecture:** A separate `cmd/repair-ledger-slack` process receives slash commands and Refresh interactions over Slack Socket Mode. It reads the existing loopback `GET /v1/cases/{id}` into a narrow DTO and posts Block Kit cards through a small Slack adapter. One bounded worker preserves update order; the ledger server, browser, domain model and SQLite schema remain unchanged.

**Tech Stack:** Go 1.26, existing `net/http` and SQLite store, `github.com/slack-go/slack` v0.36.0 with Socket Mode, Slack Block Kit, Go tests with `httptest` and fake Slack adapters.

**Spec:** `docs/superpowers/specs/2026-12-07-slack-case-card-design.md`

## Global Constraints

- This slice is read-only: no ledger writes, lifecycle controls, infrastructure actions, ticket synchronization, polling or automatic mirroring.
- Keep `cmd/repair-ledger`, its HTTP routes and the SQLite schema unchanged. Run exactly one companion process on the same host.
- Use only synthetic identities and reserved `.example` URLs in tracked files and tests; never commit workspace/team/channel/user IDs, private chat content or tokens.
- Require configured team, channel and allowed-user IDs on every command and interaction. Channel membership is the card readership boundary; this is not per-case ACL or production web authentication.
- Decode only the card DTO. Do not decode assets, component identities, external references, raw ticket status, descriptions or events into the Slack path.
- Read tokens only from `SLACK_BOT_TOKEN` and `SLACK_APP_TOKEN`; never accept them as flags, log them or include payloads in logs.
- Require a loopback HTTP ledger URL with redirects disabled and HTTPS Slack transport; use deadlines, bounded frames/responses, a bounded queue and one worker.
- Display ledger revision, ledger update time and snapshot fetch time. A ledger failure or older revision must not issue an update; a Slack timeout is an explicitly unknown outcome and is never blindly retried.
- Pin `github.com/slack-go/slack` v0.36.0; do not add a generic chat-provider abstraction or another new direct dependency.
- Create a feature branch at execution time. Do not commit or push unless the user explicitly asks.

## Review Focus

- Wrong team, channel or user must receive no case data, including through a copied Refresh interaction.
- A duplicated Socket Mode envelope must not post twice during one process lifetime; queue saturation must stay bounded and restart limitations remain documented.
- Case text containing Slack markup, mentions or long Unicode strings must be escaped and capped without changing mention behavior or exceeding Block Kit limits.
- A malformed, oversized, redirected, wrong-case or failed ledger response must produce an ephemeral error and no new/update card call.
- A failed/older ledger read must preserve the previous card; ambiguous post/update outcomes must be reported as unknown and never blindly retried; tokens, response URLs and payloads must not appear in logs.

---

### Task 1: Disclosure safeguards before credentials

**Files:**
- Modify: `.gitignore`
- Modify: `scripts/check-disclosure.sh:20-27`
- Modify: `scripts/check-disclosure_test.sh`
- Create: `.env.example`

**Interfaces:**
- Produces: ignore rules for local environment files and scanner rejection of both Slack bot and app-level token families.

- [ ] **Step 1: Add failing scanner and ignore-rule tests**

Construct synthetic `xoxb-` and `xapp-` fixtures by concatenating fragments, as the existing tests do for other secrets. Require rejection without echoing either fixture. Add `git check-ignore` assertions for `.env` and `.env.local`, and assert `.env.example` is not ignored.

- [ ] **Step 2: Run the tests and confirm the new app-token fixture escapes**

Run: `scripts/check-disclosure_test.sh`
Expected: FAIL because `xapp-` is not yet covered or the environment files are not ignored.

- [ ] **Step 3: Implement the smallest scanner and ignore changes**

Add a distinct `xapp-[A-Za-z0-9-]{10,}` scanner rule with the existing suppressed-value label. Ignore `/.env` and `/.env.*`, then negate `/.env.example`. Create `.env.example` with empty `SLACK_BOT_TOKEN=` and `SLACK_APP_TOKEN=` values only.

- [ ] **Step 4: Run focused verification**

Run: `scripts/check-disclosure_test.sh && scripts/check-disclosure.sh`
Expected: PASS with no fixture value printed.

### Task 2: Companion configuration

**Files:**
- Create: `internal/slackbridge/config.go`
- Create: `internal/slackbridge/config_test.go`

**Interfaces:**
- Produces: `Config`, `ParseConfig(ledgerURL, teamID, channelID, allowedUsers string) (Config, error)`, `ReadTokens(getenv func(string) string) (botToken, appToken string, err error)`, and `Config.Allows(teamID, channelID, userID string) bool`.

- [ ] **Step 1: Write failing configuration tests**

Cover valid loopback configuration; missing team/channel/users/tokens; wrong token prefixes; empty and duplicate user IDs; non-loopback hosts; HTTPS, credential, query and fragment rejection for the ledger URL; and exact team/channel/user allowlist checks. Assert returned errors never contain a supplied token value.

- [ ] **Step 2: Run the tests and confirm the missing-package failure**

Run: `go test ./internal/slackbridge`
Expected: FAIL because `ParseConfig`, `ReadTokens` and `Allows` do not exist.

- [ ] **Step 3: Implement configuration validation**

Define `Config` with `LedgerURL *url.URL`, `TeamID`, `ChannelID` and `AllowedUsers map[string]struct{}`. Parse users into a deduplicated set. Require `xoxb-` and `xapp-` token prefixes. Permit only `http` with `localhost` or a loopback IP and no credentials, query or fragment.

- [ ] **Step 4: Run focused verification**

Run: `go test ./internal/slackbridge && go vet ./internal/slackbridge`
Expected: PASS.

### Task 3: Narrow snapshot DTO, card rendering and command parsing

**Files:**
- Modify: `go.mod`
- Modify: `go.sum`
- Create: `internal/slackbridge/types.go`
- Create: `internal/slackbridge/card.go`
- Create: `internal/slackbridge/card_test.go`

**Interfaces:**
- Produces: `CaseSnapshot`, `ParseCaseID(text string) (string, error)`, `RenderCard(item CaseSnapshot, fetchedAt time.Time) (fallback string, blocks []slack.Block)`, `refreshBlockID = "repair_ledger_refresh_block:v1"` and `refreshActionID = "repair_ledger_refresh:v1"`.
- `CaseSnapshot` contains only ID, summary, site, contracting provider, owner, phase, blocked party, next action/owner/due time, requested/completed work, verification/return state, revision and update time.

- [ ] **Step 1: Pin the approved SDK and write failing renderer tests**

Run: `go get github.com/slack-go/slack@v0.36.0`.
Test exact `/repair-ledger <uuid>` parsing, missing/extra arguments and uppercase/malformed IDs. Render one synthetic snapshot and assert every DTO field, case ID, revision and both timestamps appear. Assert the DTO has no assets, external references, description or events fields.

Add adversarial text containing `<!channel>`, `<@U123>`, `&<>` and non-ASCII text beyond each cap. Assert markup is escaped and truncation uses Unicode code points. Inspect the Refresh block/action IDs and decode its value to assert the exact case ID and displayed revision.

- [ ] **Step 2: Run the tests and confirm the missing-renderer failure**

Run: `go test ./internal/slackbridge -run 'Test(ParseCaseID|RenderCard)'`
Expected: FAIL because the types and functions do not exist.

- [ ] **Step 3: Implement the DTO, pure renderer and parser**

Use the standard library for strict lowercase hyphenated UUID parsing. Render plain text where possible and escape every interpolated mrkdwn value. Cap summary at 500 code points and each action field at 1000. Format times in UTC RFC3339. Encode Refresh value as strict JSON with `caseId` and `revision`; include no other case data.

- [ ] **Step 4: Run focused verification and inspect the dependency diff**

Run: `go test ./internal/slackbridge && go vet ./internal/slackbridge`
Expected: PASS. Inspect `git diff -- go.mod go.sum` and confirm the only new direct module is `github.com/slack-go/slack` v0.36.0 plus required transitive modules.

### Task 4: Loopback ledger client

**Files:**
- Create: `internal/slackbridge/ledger.go`
- Create: `internal/slackbridge/ledger_test.go`

**Interfaces:**
- Consumes: existing `GET /v1/cases/{id}`, Task 2 URL validation and Task 3 `CaseSnapshot`.
- Produces: `NewLedgerClient(baseURL *url.URL, client *http.Client) (*LedgerClient, error)` and `(*LedgerClient).Case(ctx context.Context, id string) (CaseSnapshot, error)`; sentinel `ErrCaseNotFound` and `ErrInvalidLedgerResponse`.

- [ ] **Step 1: Write failing client tests against real and fake HTTP handlers**

Use `httpapi.New` with temporary SQLite for success and not-found. Use bounded fake handlers for malformed JSON, trailing JSON, wrong returned ID, zero revision, non-200 status, redirect, oversized body and timeout. Assert additive unknown fields are ignored, asset/event JSON never reaches `CaseSnapshot`, and errors do not contain response bodies.

- [ ] **Step 2: Run the tests and confirm the missing-client failure**

Run: `go test ./internal/slackbridge -run 'TestLedgerClient'`
Expected: FAIL because `LedgerClient` does not exist.

- [ ] **Step 3: Implement the client**

Require the same loopback URL rules in the constructor. Clone the injected client and force `CheckRedirect` to `http.ErrUseLastResponse`; require a non-zero timeout in `main`. Resolve `/v1/cases/{id}` without accepting a caller-controlled host/path. Use a 1 MiB-plus-one bounded reader, exactly one JSON value and additive-field-tolerant decoding into `CaseSnapshot`. Require returned ID match and positive revision. Map 404 to `ErrCaseNotFound`; never copy an error body into an error.

- [ ] **Step 4: Run focused verification**

Run: `go test ./internal/slackbridge -run 'TestLedgerClient' && go vet ./internal/slackbridge`
Expected: PASS.

### Task 5: Bridge behavior and paced Slack Web API adapter

**Files:**
- Create: `internal/slackbridge/chat.go`
- Create: `internal/slackbridge/chat_test.go`
- Create: `internal/slackbridge/bridge.go`
- Create: `internal/slackbridge/bridge_test.go`

**Interfaces:**
- Consumes: Tasks 2–4.
- Produces: `Chat`, `NewSlackChat(botToken string) *SlackChat`, `NewPacedChat(inner Chat, now func() time.Time, sleep func(context.Context, time.Duration) error) Chat`, `NewBridge(config Config, ledger *LedgerClient, chat Chat, now func() time.Time) *Bridge`, `(*Bridge).HandleCommand(ctx context.Context, cmd slack.SlashCommand) error`, `(*Bridge).HandleRefresh(ctx context.Context, callback slack.InteractionCallback) error`, and `(*Bridge).NotifyBusy(ctx context.Context, teamID, channelID, userID string) error`.

`Chat` has exactly three methods:

```go
PostCard(ctx context.Context, channelID, fallback string, blocks []slack.Block) error
UpdateCard(ctx context.Context, channelID, messageTS, fallback string, blocks []slack.Block) error
PostEphemeral(ctx context.Context, channelID, userID, text string) error
```

- [ ] **Step 1: Write failing bridge and pacing tests**

Using the real ledger handler and fake `Chat`, cover initial post; Refresh after edit; an older fetched revision; invalid command/block/action/value; unknown case; wrong team/channel/user on both entry points; ledger failure; Slack post/update/429 failure; and malformed callback missing channel, timestamp or action. Assert wrong team/channel produces no ledger or `Chat` call, including no cross-channel ephemeral error. Assert disallowed/failed reads make no card call and failed/older ledger reads make no update call. For ambiguous Slack post/update errors, assert one unknown-outcome ephemeral attempt in the configured channel and no automatic retry.

For pacing, use injected clock/sleep and assert a second card call in the configured channel waits one second after the previous call, ephemeral errors bypass pacing, and an ambiguous post error is not retried.

- [ ] **Step 2: Run the tests and confirm the missing-bridge failure**

Run: `go test ./internal/slackbridge -run 'Test(Bridge|PacedChat)'`
Expected: FAIL because `Bridge` and `PacedChat` do not exist.

- [ ] **Step 3: Implement the bridge and concrete adapters**

On every path, enforce `Config.Allows` before reading the ledger. Accept only `/repair-ledger` and one block action matching both exact IDs. Validate canonical case ID, displayed revision, configured channel and original message timestamp. Fetch once; if Refresh returns an older revision, report an error without updating. Otherwise render with the injected clock and call only the required `Chat` method. Wrong team/channel returns without any Slack call. Other failures best-effort post one generic ephemeral error only when the source team/channel is configured; Slack post/update errors say the outcome is unknown. Preserve the original error for category-only logging. `NotifyBusy` applies the same team/channel/user checks.

Implement `SlackChat` with `PostMessageContext`, `UpdateMessageContext` and `PostEphemeralContext`. Pass fallback text plus blocks, disable link names, parsing and unfurls, and use `MsgOptionAsUser(true)` for update. Do not enable SDK debug logging or retry an ambiguous post/update automatically. Wrap the adapter in `PacedChat` in `main`; protect pacing state with a mutex even though the runtime uses one worker.

- [ ] **Step 4: Run focused verification**

Run: `go test ./internal/slackbridge -run 'Test(Bridge|SlackChat|PacedChat)' && go vet ./internal/slackbridge`
Expected: PASS.

### Task 6: Socket Mode executable, bounded queue and retry suppression

**Files:**
- Create: `internal/slackbridge/dedupe.go`
- Create: `internal/slackbridge/dedupe_test.go`
- Create: `internal/slackbridge/socket.go`
- Create: `internal/slackbridge/socket_test.go`
- Create: `cmd/repair-ledger-slack/main.go`
- Create: `cmd/repair-ledger-slack/main_test.go`
- Modify: `.gitignore`

**Interfaces:**
- Consumes: Tasks 2–5 and `socketmode.Client.RunContext`.
- Produces: `NewEnvelopeCache(now func() time.Time) *EnvelopeCache`, `(*EnvelopeCache).SeenOrAdd(id string) bool`, `Work`, `Work.Handle(ctx context.Context, bridge *Bridge) error`, `NewSocketHandler(config Config, bridge *Bridge, seen *EnvelopeCache, queue chan<- Work) *SocketHandler`, and `(*SocketHandler).Handle(ctx context.Context, acker SocketAcker, evt socketmode.Event) error`.
- `SocketAcker` requires `AckCtx(ctx context.Context, envelopeID string, payload any) error`, which `*socketmode.Client` satisfies.

- [ ] **Step 1: Write failing event, queue and dedupe tests**

Cover first versus duplicate envelope, expiry, capacity eviction, missing request, acknowledgement failure, wrong event data type, slash/Refresh dispatch, full queue and no handling after failed acknowledgement. Assert wrong team/channel/user consumes neither dedupe nor queue capacity and produces no Slack call. Assert queue-full behavior sends only a generic busy ephemeral to an authorized configured context and starts no ledger read. Use a fake `SocketAcker`; do not open a WebSocket.

- [ ] **Step 2: Run the tests and confirm the missing-event-handler failure**

Run: `go test ./internal/slackbridge -run 'Test(EnvelopeCache|SocketHandler)'`
Expected: FAIL because these types do not exist.

- [ ] **Step 3: Implement bounded dedupe and event dispatch**

Use a one-hour TTL and 4096-entry maximum for the process-local cache. Decode slash/interactive data into `Work`, acknowledge its request, and stop on acknowledgement failure. Check `Config.Allows` before touching dedupe or queue capacity; wrong-context events end after acknowledgement. Discard a previously seen envelope, then enqueue nonblockingly to the supplied 16-slot queue. On saturation call `NotifyBusy` with a two-second context and return the queue error, joining any notification error. The worker repeats authorization before any ledger read.

- [ ] **Step 4: Implement the companion entrypoint and fixed worker**

Parse flags/environment, construct clients, wrap Slack in `PacedChat`, and configure Socket Mode with debug disabled and a 1 MiB read limit. Run `RunContext` with SIGINT/SIGTERM cancellation. The receiver acknowledges/enqueues; exactly one worker reads the queue and handles each item with a ten-second context. Use fixed goroutines, cancellation and a wait group; never spawn per-event handlers. Log categories without payloads, response URLs or error bodies. Add `/repair-ledger-slack` to `.gitignore`.

- [ ] **Step 5: Run focused and race verification**

Run: `go test ./internal/slackbridge ./cmd/repair-ledger-slack && go test -race ./internal/slackbridge ./cmd/repair-ledger-slack && go vet ./... && go build ./cmd/repair-ledger-slack`
Expected: PASS and a successful build.

### Task 7: Documentation, CI and whole-change verification

**Files:**
- Create: `docs/slack.md`
- Modify: `README.md`
- Modify: `docs/design.md`
- Modify: `docs/concept.md`
- Modify: `scripts/allowed-public-urls.txt`
- Modify: `.github/workflows/ci.yml`

**Interfaces:**
- Consumes: the working companion from Task 6.
- Produces: reproducible same-host setup, least-privilege Slack setup and explicit operating limitations; CI builds both commands.

- [ ] **Step 1: Add the public references and CI build expectation**

Add the Slack documentation URLs used by `docs/slack.md` to the allowlist and make CI run `go build ./cmd/repair-ledger-slack`. Add no live IDs or credential-shaped placeholders. Run the disclosure test and scan before writing the operational guide; fix flagged examples rather than weakening the scanner.

- [ ] **Step 2: Document setup and snapshot semantics**

Document two same-host processes, Slack app creation, bot scopes `chat:write` and `commands`, app-level scope `connections:write`, Socket Mode, `/repair-ledger`, inviting the bot, environment-based tokens, team/channel/user allowlists and startup order. Include [Socket Mode](https://docs.slack.dev/apis/events-api/using-socket-mode/) and [chat.update](https://docs.slack.dev/reference/methods/chat.update).

State that every channel member can read a posted card, so channel membership must be the authorized audience. Wrong-team/channel events receive no Slack response. Explain that a Slack timeout has an unknown outcome and requires an explicit later Refresh, while a ledger failure leaves the card untouched. Update scope statements so the core server still has no outbound calls while the optional companion sends the narrow DTO only on demand. State no automatic sync, per-case ACL, exactly-once delivery, write controls, off-host use or real operational data without separate approval.

- [ ] **Step 3: Run the complete automated feedback loops**

Run:

```sh
go vet ./...
go test ./...
go test -race ./...
go build ./cmd/repair-ledger
go build ./cmd/repair-ledger-slack
node --test web/logic.test.mjs
examples/api_test.sh
scripts/check-disclosure_test.sh
scripts/check-disclosure.sh
```

Expected: every command exits zero. Inspect the complete diff and dependency changes; do not claim success if any command could not run.

- [ ] **Step 4: Perform the opt-in live smoke test with synthetic data only**

After the user completes Slack app installation/OAuth in a test workspace, start the ledger with bundled synthetic seed and the companion with test allowlists. Verify initial card, Refresh after a web edit, rejection in another channel/as another user, failed-ledger preservation, Socket Mode reconnect and SIGTERM shutdown. Capture no private screenshot or log. If credentials or a test workspace are unavailable, report the live smoke as not run rather than inferring it from unit tests.

- [ ] **Step 5: Independent review and handoff**

Have a fresh reviewer check the whole diff against the spec, especially team/channel/user authorization, channel readership, secret handling, queue/retry behavior and stale-card semantics. Report system effect and new coupling. Leave the branch uncommitted unless the user explicitly requests a commit or push.
