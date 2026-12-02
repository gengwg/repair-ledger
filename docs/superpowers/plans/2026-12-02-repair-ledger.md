# Repair Ledger Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build a clean-room, locally runnable repair-case ledger for GPU and neocloud operators, with safe concurrent writes, verification-gated closure, synthetic examples and a dependency-free browser UI.

**Architecture:** A standard-library Go HTTP server serves JSON endpoints and embedded static assets. A small domain package owns validation and lifecycle decisions; a `database/sql` SQLite store owns transactions, idempotency and event history. Browser modules use the same API as external clients and never bypass its rules.

**Tech Stack:** Go 1.26, `net/http`, `database/sql`, `modernc.org/sqlite` v1.64.0, HTML/CSS/JavaScript modules, Node.js built-in test runner, SVG and Chromium.

**Spec:** `docs/design.md`

## Global Constraints

- The model is intentionally industry-neutral and assumes no GPU vendor, cloud provider, ticketing product or company process.
- No real organization, customer, facility, cluster, vendor, credential, internal URL or infrastructure data.
- No proprietary source, documentation, diagrams, schema or data may be consulted or copied for this implementation.
- No outbound synchronization or infrastructure mutation; external tickets are person-curated links only.
- The server binds to loopback and uses an explicit synthetic actor header, not authentication.
- Writes are transactional; creates require an idempotency key and updates require `If-Match`.
- A closed case is read-only; recurrence creates a linked triage case instead.
- The browser has no framework, package manager, third-party asset or build step.
- All sample records are visibly synthetic and use reserved `.example` hostnames.
- A private GitHub repository is used for the first hosted review; public visibility requires separate human approval of the complete diff, research citations, tests, browser evidence, disclosure scans and MIT license.

## Review Focus

- A retry arriving concurrently with the original create must return one case and one event, never two records.
- A stale or malformed revision must not overwrite newer work; a byte-for-byte semantic no-op must not advance the revision.
- An external URL containing user information, a query, a fragment or a non-HTTPS scheme must be rejected rather than sanitized silently.
- Pagination must remain stable when a case is updated between pages, and a cursor must not be reusable with different filters.
- Browser-originated strings, including ticket status and event summaries, must appear as text and must not become markup or script.

---

### Task 1: Domain model and lifecycle

**Files:**
- Create: `go.mod`
- Create: `internal/domain/types.go`
- Create: `internal/domain/validate.go`
- Create: `internal/domain/lifecycle.go`
- Create: `internal/domain/filter.go`
- Test: `internal/domain/validate_test.go`
- Test: `internal/domain/lifecycle_test.go`
- Test: `internal/domain/filter_test.go`

**Interfaces:**
- Consumes: only the Go standard library.
- Produces: `Editable`, `Case`, `Asset`, `Component`, `ExternalRef`, `Event`, `ListOptions`, `DuplicateWarning`; `ValidateCreate(Editable) error`, `ValidateUpdate(current Case, next Editable) error`, `RelatedEditable(Case) Editable`, `FilterCases([]Case, ListOptions, time.Time) []Case`, `FindDuplicates([]Case) []DuplicateWarning`.

- [ ] **Step 1: Initialize the module and write failing validation tests**

Run `go mod init repair-ledger`, then set the Go directive to `1.26`. Add table tests that construct a valid accelerator case and independently remove required identities, supply invalid phases, duplicate a ticket tuple, and test unsafe links:

```go
func TestValidateCreateRejectsUnsafeExternalURL(t *testing.T) {
	input := validEditable()
	input.ExternalRefs[0].URL = "https://user@tickets.example/cases/1001?token=secret"
	if err := domain.ValidateCreate(input); err == nil {
		t.Fatal("expected credentialed query URL to be rejected")
	}
}

func TestValidateUpdateRequiresIndependentVerification(t *testing.T) {
	current := validCase(domain.PhaseVerification)
	next := current.Editable
	next.Phase = domain.PhaseClosed
	next.ReturnToServiceStatus = domain.ReturnApproved
	if err := domain.ValidateUpdate(current, next); err == nil {
		t.Fatal("expected closure without passed verification to fail")
	}
}
```

- [ ] **Step 2: Run the tests and confirm the missing implementation failure**

Run `go test ./internal/domain`.
Expected: compilation fails because the domain files and symbols do not exist.

- [ ] **Step 3: Implement the model, validation and recurrence reset**

Define string enums for the six phases, five blocked parties, three verification states and four return-to-service states. Require summary, site, contracting provider, owner and at least one asset. Require each asset to name a facility and at least one durable identity (`providerAssetId`, `chassisSerial` or `systemUuid`). Require component kind plus serial or UUID when a component is present.

Trim strings during validation without mutating the caller. Reject duplicate `(system, provider, ticketId)` tuples within one case. Parse optional due and maintenance timestamps as RFC3339 and require maintenance end after start. Use `net/url` to require HTTPS, a hostname, no user info, no raw query and no fragment.

Implement the lifecycle chain and no-op handling:

```go
var nextPhase = map[Phase]Phase{
	PhaseTriage:              PhaseProviderEngaged,
	PhaseProviderEngaged:     PhaseMaintenanceScheduled,
	PhaseMaintenanceScheduled: PhaseRepairComplete,
	PhaseRepairComplete:      PhaseVerification,
	PhaseVerification:        PhaseClosed,
}

func RelatedEditable(source Case) Editable {
	next := source.Editable
	next.Summary = "Related: " + source.Summary
	next.Phase = PhaseTriage
	next.BlockedOn = BlockedNone
	next.NextAction = "Triage the related recurrence"
	next.NextActionOwner = source.Owner
	next.NextActionDueAt = nil
	next.RequestedAction = ""
	next.CompletedAction = ""
	next.MaintenanceStart = nil
	next.MaintenanceEnd = nil
	next.VerificationStatus = VerificationPending
	next.VerificationSummary = ""
	next.ReturnToServiceStatus = ReturnPending
	for i := range next.Assets {
		for j := range next.Assets[i].Components {
			next.Assets[i].Components[j].ReplacementSerial = ""
			next.Assets[i].Components[j].ReplacementUUID = ""
		}
	}
	return next
}
```

Clone slices before changing them so the source case cannot be mutated. A no-op update is valid even when closed; any changed closed case returns `ErrClosed`. Verification failure or return rejection cannot close. Closing requires `passed`, a nonempty verification summary, and `approved` or `not_applicable`.

- [ ] **Step 4: Implement deterministic filtering and duplicate warnings**

Support exact phase, blocked party, site, provider and owner filters plus `active`, `overdue`, `closed` and `all` views. Sort by `(createdAt, id)` ascending. Compare due time against the supplied `asOf`, never `time.Now()` inside the filter. Group active cases by the trimmed ticket tuple and return only groups containing at least two distinct case IDs.

Add tests for an overdue boundary equal to `asOf` (not overdue), one microsecond before `asOf` (overdue), stable ordering and closed duplicates being excluded.

- [ ] **Step 5: Run the focused tests and commit**

Run `go test ./internal/domain` and `go vet ./internal/domain`.
Expected: all tests pass.

```bash
git add go.mod internal/domain/types.go internal/domain/validate.go internal/domain/lifecycle.go internal/domain/filter.go internal/domain/validate_test.go internal/domain/lifecycle_test.go internal/domain/filter_test.go
git commit -S -m "feat(domain): add repair case lifecycle rules"
```

### Task 2: Transactional SQLite store

**Files:**
- Create: `internal/store/sqlite.go`
- Create: `internal/store/migrations.sql`
- Create: `internal/store/cases.go`
- Create: `internal/store/list.go`
- Create: `internal/store/errors.go`
- Test: `internal/store/cases_test.go`
- Test: `internal/store/concurrency_test.go`
- Modify: `go.mod`
- Create: `go.sum`

**Interfaces:**
- Consumes: all Task 1 domain interfaces.
- Produces: `Open(path string) (*Store, error)`, `Close() error`, `Create(ctx, actor, key string, input domain.Editable) (domain.Case, error)`, `Get(ctx, id string) (domain.Case, error)`, `Update(ctx, actor, id string, expectedRevision int64, input domain.Editable) (domain.Case, error)`, `CreateRelated(ctx, actor, key, sourceID string) (domain.Case, error)`, `List(ctx, domain.ListOptions, asOf time.Time) ([]domain.Case, []domain.DuplicateWarning, error)`.

- [ ] **Step 1: Pin the driver and write failing persistence tests**

Run `go get modernc.org/sqlite@v1.64.0`. Write integration tests using `filepath.Join(t.TempDir(), "cases.db")`. Cover create/get round-trip, idempotent replay, conflicting key reuse, stale update, no-op update, closed update, related reset and relation visibility from both cases:

```go
first, err := store.Create(ctx, "test-actor", "create-1", validEditable())
if err != nil { t.Fatal(err) }
replay, err := store.Create(ctx, "test-actor", "create-1", validEditable())
if err != nil { t.Fatal(err) }
if first.ID != replay.ID || replay.Revision != 1 || len(replay.Events) != 1 {
	t.Fatalf("replay changed the case: %#v", replay)
}
```

- [ ] **Step 2: Confirm the store tests fail before implementation**

Run `go test ./internal/store`.
Expected: compilation fails because `Open` and the store methods are absent.

- [ ] **Step 3: Implement schema and connection setup**

Use the documented `sqlite` driver name and a trusted DSN built from the configured local file. Set `_pragma=foreign_keys(1)`, `_pragma=journal_mode(WAL)` and `_pragma=busy_timeout(5000)`. Set `MaxOpenConns(1)` so this small single-file demo serializes writers deterministically. Ping and run embedded migrations before returning.

Create tables for case JSON plus indexed lifecycle columns, idempotency keys, ordered case links and events. Use foreign keys and unique indexes; retain only the newest 100 events after each inserted event. Store timestamps as UTC RFC3339Nano text.

```sql
CREATE TABLE IF NOT EXISTS cases (
  id TEXT PRIMARY KEY,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  revision INTEGER NOT NULL,
  phase TEXT NOT NULL,
  site TEXT NOT NULL,
  provider TEXT NOT NULL,
  owner TEXT NOT NULL,
  blocked_on TEXT NOT NULL,
  next_action_due_at TEXT,
  payload TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS idempotency (
  key TEXT PRIMARY KEY,
  request_hash TEXT NOT NULL,
  case_id TEXT NOT NULL REFERENCES cases(id)
);
CREATE TABLE IF NOT EXISTS case_links (
  case_id TEXT NOT NULL REFERENCES cases(id),
  related_case_id TEXT NOT NULL REFERENCES cases(id),
  PRIMARY KEY (case_id, related_case_id),
  CHECK (case_id < related_case_id)
);
```

- [ ] **Step 4: Implement transactional create, replay and update**

Canonicalize the validated input with `json.Marshal` and hash it with SHA-256. Inside one transaction, look up the idempotency key first: equal hash returns the stored case; different hash returns `ErrIdempotencyConflict`. New creates get a crypto-random UUID, revision 1 and one server-owned event. Updates reload the row in the same transaction, compare revisions before validation, preserve no-op behavior and increment exactly once for a meaningful write.

Implement `CreateRelated` with its own required idempotency key. Link the new case to the source and all of the source's existing relations without modifying the old case. Marshal stored payloads with `Events` and `RelatedCaseIDs` cleared; hydrate those computed fields from their tables on every read.

- [ ] **Step 5: Prove concurrent writers cannot lose work**

Start two goroutines with the same original revision and different summaries. Assert exactly one succeeds, the other returns `ErrRevisionConflict`, and the stored revision is 2. Also run ten concurrent identical creates with one key and assert one distinct ID, one event and no error.

Run `go test ./internal/store` and `go test -race ./internal/store`.
Expected: all tests pass.

- [ ] **Step 6: Commit the store**

```bash
git add go.mod go.sum internal/store/sqlite.go internal/store/migrations.sql internal/store/cases.go internal/store/list.go internal/store/errors.go internal/store/cases_test.go internal/store/concurrency_test.go
git commit -S -m "feat(store): add transactional SQLite case repository"
```

### Task 3: HTTP API, filters and stable pagination

**Files:**
- Create: `internal/httpapi/server.go`
- Create: `internal/httpapi/cases.go`
- Create: `internal/httpapi/list.go`
- Create: `internal/httpapi/respond.go`
- Test: `internal/httpapi/cases_test.go`
- Test: `internal/httpapi/list_test.go`

**Interfaces:**
- Consumes: Task 2 store methods and Task 1 `ListOptions`.
- Produces: `New(store *store.Store, assets http.Handler, now func() time.Time) http.Handler`; JSON list response `{cases, nextCursor, asOf, warnings}` and error response `{error:{code,message}}`.

- [ ] **Step 1: Write failing HTTP integration tests**

Use `httptest.NewServer` against a temporary store. Test JSON unknown-field rejection, a missing actor on writes, missing idempotency key, missing or malformed `If-Match`, conflict status codes, read-only closed cases and the related endpoint. Assert a repeated create does not increase the event count.

```go
req := httptest.NewRequest(http.MethodPut, "/v1/cases/"+created.ID, body)
req.Header.Set("X-Demo-Actor", "test-actor")
req.Header.Set("If-Match", strconv.FormatInt(created.Revision, 10))
rr := httptest.NewRecorder()
handler.ServeHTTP(rr, req)
if rr.Code != http.StatusOK { t.Fatalf("update: %d %s", rr.Code, rr.Body.String()) }
```

- [ ] **Step 2: Write failing list and cursor tests**

Create three cases in a known order and request `limit=1`. Follow `nextCursor` and assert every ID appears once. Reuse a cursor with a changed owner filter and expect `400 invalid_cursor`. Update a case between pages and prove its original creation-order position does not move. Verify duplicate warnings identify the active cases and ticket tuple.

- [ ] **Step 3: Run the API tests to capture the expected failure**

Run `go test ./internal/httpapi`.
Expected: compilation fails because the handlers and response types are absent.

- [ ] **Step 4: Implement strict JSON handlers and consistent errors**

Use Go 1.26 method/path patterns for exactly five API routes. Limit request bodies to 1 MiB, reject unknown fields and trailing JSON values, and require `X-Demo-Actor` on all writes. Return 400 for malformed input, 404 for absent cases, 409 for idempotency/revision/closed conflicts and 422 for domain validation. Do not retry failed writes automatically.

Set `Content-Type: application/json`, `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer` and a restrictive content security policy on every response. Keep API responses separate from the static-asset handler.

- [ ] **Step 5: Implement bounded cursor pagination**

Default to 20 records and cap `limit` at 50. Encode a versioned cursor as base64url JSON containing the last `(createdAt,id)`, the first page's `asOf`, and a SHA-256 hash of normalized filters. Validate all filter values before querying. Apply the filter to all records, return warnings across active records, and slice only after stable ordering.

- [ ] **Step 6: Run API tests and commit**

Run `go test ./internal/httpapi` and `go test -race ./internal/httpapi`.
Expected: all tests pass.

```bash
git add internal/httpapi/server.go internal/httpapi/cases.go internal/httpapi/list.go internal/httpapi/respond.go internal/httpapi/cases_test.go internal/httpapi/list_test.go
git commit -S -m "feat(api): expose safe repair case workflows"
```

### Task 4: Dependency-free web application

**Files:**
- Create: `web/web.go`
- Create: `web/index.html`
- Create: `web/styles.css`
- Create: `web/logic.mjs`
- Create: `web/app.js`
- Test: `web/logic.test.mjs`
- Modify: `internal/httpapi/server.go`
- Test: `internal/httpapi/static_test.go`

**Interfaces:**
- Consumes: every Task 3 endpoint.
- Produces: `web.Assets() http.Handler`; browser helpers `isOverdue`, `ticketKey`, `validateDraft`, `relatedDraft` and `formatRevision` for Node tests and the browser.

- [ ] **Step 1: Write failing UI-logic and static-serving tests**

Use Node's built-in `node:test` and `assert/strict` for overdue boundaries, ticket normalization, required identities and recurrence reset. Add a Go test proving `/` serves HTML, `/app.js` serves JavaScript, unknown paths return 404 and responses carry the CSP.

```js
test('a due time equal to asOf is not overdue', () => {
  assert.equal(isOverdue({ phase: 'triage', nextActionDueAt: '2030-01-01T00:00:00Z' }, '2030-01-01T00:00:00Z'), false)
})
```

- [ ] **Step 2: Run the tests and confirm failure**

Run `node --test web/logic.test.mjs` and `go test ./internal/httpapi -run Static`.
Expected: Node cannot import the module and the Go static test fails.

- [ ] **Step 3: Build the accessible static shell and queue**

Create semantic header, navigation, main regions, forms, labels, status live regions and a responsive queue table. Provide view, phase, blocked party, site, provider, owner and limit controls. Render duplicate and overdue badges from server data. Use DOM creation and `textContent` for every record value; do not assign case data to `innerHTML`.

Embed the assets with `embed.FS`. The document CSP allows only same-origin scripts, styles, images and connections, with no inline script.

- [ ] **Step 4: Build multi-asset create and full edit workflows**

Provide buttons to add/remove assets, components and external references. Fields cover every editable property, including replacement serial/UUID, ownership, maintenance, verification and return-to-service state. Creates generate one crypto-random idempotency key per form attempt and retain it for a manual retry after a network failure.

Edits send the loaded revision as `If-Match`. On 409, preserve the draft and display an explicit **Load latest** button; never overwrite or retry silently. On a rejected close, show the server's actionable error while retaining all fields. Provide a related-case action that calls the related endpoint with a fresh idempotency key.

- [ ] **Step 5: Add responsive original styling and run logic tests**

Use system fonts, high-contrast colors, visible focus states and no external assets. Run `node --test web/logic.test.mjs`, `go test ./internal/httpapi` and `go vet ./...`.
Expected: all tests pass.

- [ ] **Step 6: Commit the UI**

```bash
git add web/web.go web/index.html web/styles.css web/logic.mjs web/app.js web/logic.test.mjs internal/httpapi/server.go internal/httpapi/static_test.go
git commit -S -m "feat(web): add repair queue and case editor"
```

### Task 5: Runnable server, synthetic seed and examples

**Files:**
- Create: `cmd/repair-ledger/main.go`
- Create: `internal/demo/seed.go`
- Create: `examples/seed.json`
- Create: `examples/create.json`
- Create: `examples/api.sh`
- Test: `internal/demo/seed_test.go`
- Test: `cmd/repair-ledger/main_test.go`

**Interfaces:**
- Consumes: Task 2 store, Task 3 handler and Task 4 assets.
- Produces: flags `-addr` (default `127.0.0.1:8080`), `-db` (default `repair-ledger.db`) and `-seed` (default `examples/seed.json`); `Seed(ctx, *store.Store, io.Reader) error`.

- [ ] **Step 1: Write failing seed and startup tests**

Seed at least one multi-asset accelerator repair, one shared-fabric repair with a duplicate active ticket reference, one overdue case and one verified closed case. Use generic names and reserved `.example` URLs. Test that seeding twice preserves IDs and event counts. Test that `0.0.0.0:8080` and `:8080` are rejected as non-loopback addresses.

- [ ] **Step 2: Run the tests to verify failure**

Run `go test ./internal/demo ./cmd/repair-ledger`.
Expected: compilation fails because seed and main functions are absent.

- [ ] **Step 3: Implement seeding through real domain and store methods**

Decode synthetic seed records, create each in triage with a stable idempotency key, then advance through the normal lifecycle using revisions. Do not insert a final state directly into SQL. Return validation errors with the seed record index. Skip seeding when the database already contains cases.

- [ ] **Step 4: Implement the localhost server and client example**

Validate the listen host with `net.SplitHostPort` and accept only `localhost` or a loopback IP. Use `http.Server` with read-header, read, write and idle timeouts plus graceful shutdown on SIGINT/SIGTERM. `examples/api.sh` uses `curl --connect-timeout` and the same idempotency and revision headers as the UI, with no external endpoint.

- [ ] **Step 5: Run and inspect a real server smoke test**

Run `go test ./...`, start the server on `127.0.0.1:18080` with a temporary database, request `/health`, `/v1/cases?view=all` and `/`, then stop that exact PID. Assert healthy status, seeded cases and HTML content.

- [ ] **Step 6: Commit the runnable demo**

```bash
git add cmd/repair-ledger/main.go cmd/repair-ledger/main_test.go internal/demo/seed.go internal/demo/seed_test.go examples/seed.json examples/create.json examples/api.sh
git commit -S -m "feat(demo): add localhost server and synthetic seed"
```

### Task 6: Concept, industry references, license and original diagrams

**Files:**
- Create: `README.md`
- Create: `LICENSE`
- Create: `docs/concept.md`
- Create: `docs/disclosure.md`
- Modify: `docs/design.md`
- Create: `diagrams/architecture.svg`
- Create: `diagrams/lifecycle.svg`
- Create: `diagrams/architecture.png`
- Create: `diagrams/lifecycle.png`

**Interfaces:**
- Consumes: implemented behavior and verified public research sources.
- Produces: a quick start, concept explanation, publication rules and diagrams matching the actual code.

- [ ] **Step 1: Write the concept and industry context**

Explain the problem for accelerator, chassis, fabric and facility repairs. Add a sourced industry-context section from the independently verified public research. Link each claim to its canonical engineering blog, documentation or product page; distinguish observed product capabilities from this project's design choices. Do not imply endorsement or claim that no competing product exists.

- [ ] **Step 2: Write the README, MIT license and disclosure rules**

The README contains prerequisites, `go run ./cmd/repair-ledger`, API examples, test commands, screenshots, security limitations and an explicit statement that the actor header is not authentication. Use `Copyright (c) 2026 Repair Ledger contributors` in the MIT license. Document reserved example identities and the prohibition on committing real operational data.

- [ ] **Step 3: Draw original architecture and lifecycle SVGs**

Use accessible titles/descriptions, generic labels and only shapes drawn for this project. Architecture shows browser, API, domain and SQLite with no outbound integration. Lifecycle shows triage through closure, failed verification remaining active, and related recurrence entering a new triage case.

- [ ] **Step 4: Export and inspect diagram PNGs**

Use the locally installed Chromium through `puppeteer-core`, wait for `networkidle0`, and export at a fixed 1440×900 viewport. Read the resulting images once to check text clipping and layout. Keep all generated evidence under the current worktree's `tmp/` hierarchy.

- [ ] **Step 5: Check documentation against behavior and commit**

Verify every route, command, field name and lifecycle claim against the implementation. Run `rg` for unfinished prose and disclosure terms. Update the design status from draft to implemented reference design without changing approved scope.

```bash
git add README.md LICENSE docs/concept.md docs/disclosure.md docs/design.md docs/superpowers/plans/2026-12-02-repair-ledger.md diagrams/architecture.svg diagrams/lifecycle.svg diagrams/architecture.png diagrams/lifecycle.png
git commit -S -m "docs: explain repair ledger for hardware operators"
```

### Task 7: CI, disclosure checks and full verification

**Files:**
- Create: `.github/workflows/ci.yml`
- Create: `scripts/check-disclosure.sh`
- Create: `.gitignore`
- Test: `scripts/check-disclosure_test.sh`

**Interfaces:**
- Consumes: all previous tasks.
- Produces: repeatable local and CI verification with no external runtime services.

- [ ] **Step 1: Write and test the disclosure scanner**

Scan tracked files and commit subjects/bodies for private-key material, common token formats, non-example HTTP URLs and a caller-supplied local denylist. The public script must not contain private names. Test that clean synthetic content passes and that a temporary tracked fixture containing a fake non-example URL or fake token fails without printing the sensitive value.

- [ ] **Step 2: Add CI and local ignore rules**

Run formatting checks, `go vet ./...`, `go test ./...`, `go test -race ./...`, `go build ./cmd/repair-ledger`, `node --test web/logic.test.mjs` and the disclosure script on a current Ubuntu GitHub Actions runner. Pin the SQLite dependency through `go.sum`. Ignore the local database, built server and evidence files.

- [ ] **Step 3: Run every local quality gate**

Run `gofmt -w` only on Go files in this repository, then:

```bash
go vet ./...
go test ./...
go test -race ./...
go build ./cmd/repair-ledger
node --test web/logic.test.mjs
scripts/check-disclosure.sh
```

Expected: every command exits zero.

- [ ] **Step 4: Commit verification automation**

```bash
git add .github/workflows/ci.yml scripts/check-disclosure.sh scripts/check-disclosure_test.sh .gitignore
git commit -S -m "ci: verify tests builds and disclosure rules"
```

### Task 8: Real Chromium end-to-end acceptance and publication packet

**Files:**
- Create: no permanent application files unless a verified defect requires a fix and regression test.
- Create outside the public repository but under `tmp/`: browser runner, screenshots, console/request logs and final disclosure reports.

**Interfaces:**
- Consumes: the real server and real static UI on loopback.
- Produces: reproducible evidence for every approved acceptance flow.

- [ ] **Step 1: Launch the real application with an isolated database**

Start `go run ./cmd/repair-ledger -addr 127.0.0.1:18080 -db <tmp-database>` in the background. Confirm `/health` and the seeded queue with curl before opening Chromium.

- [ ] **Step 2: Walk every workflow in Chromium**

Using `puppeteer-core` and `networkidle0`, exercise: seeded queue and duplicate badge; overdue filter; multi-asset/multi-component create; idempotent manual retry; detail rendering; edit; a close rejected for missing verification; successful phase advancement with passed verification and approved return; closed read-only behavior; related recurrence reset; and stale-revision conflict with draft preservation followed by explicit latest reload. Capture before/after screenshots and record every console error, page error and failed request.

- [ ] **Step 3: Verify persistence and accessibility basics**

Reload the browser and confirm the created and edited records survive. Navigate the main workflow by keyboard, inspect accessible names for form controls, verify visible focus and test a narrow mobile viewport. Assert zero console errors, page errors, unexpected external requests and failed same-origin API requests.

- [ ] **Step 4: Run the complete disclosure review**

Scan all tracked file contents, filenames, SVG/PNG metadata where extractable, the entire git log and any drafted repository description. Run the local private-term denylist without committing or printing it. Inventory every dependency and outbound URL. Confirm only loopback runtime traffic occurred during the browser run.

- [ ] **Step 5: Obtain an independent whole-branch review**

Dispatch a fresh reviewer that reads only this clean-room repository and public research. Supply the approved design, full diff and test evidence. Fix every Critical or Important finding with a regression test and rerun all affected checks. Do not expose proprietary implementation material to the reviewer.

- [ ] **Step 6: Host privately, then present the public-visibility approval packet**

After the independent pre-push review and disclosure gates pass, create or select the operator-approved private GitHub repository named `repair-ledger`, push the signed commits, and share it for private review. Report the repository file list, commit list, test counts, browser evidence paths, research sources, disclosure results and remaining limitations. The MIT license is present from the first private push. Changing the private repository to public remains blocked until the human explicitly approves the repository owner, name, public visibility, MIT license and complete contents.
