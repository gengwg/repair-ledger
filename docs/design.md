# Repair Ledger — clean-room design

**Status:** Implemented reference design
**Audience:** GPU and neocloud operators, and anyone who operates physical
hardware across more than one site
**License:** MIT

## Purpose

Repair Ledger is a small, independent reference project for a simple idea: a
physical repair needs one durable case record even when the work spans several
sites, assets, vendors and ticket systems. The case follows the work from triage
through repair, independent verification and return to service.

The model is intentionally industry-neutral. It fits accelerator fleets,
chassis, high-speed fabric, shared switches and facility equipment without
assuming a particular GPU vendor, cloud provider, ticketing product or company
process.

This project is written from scratch to demonstrate that idea. It is not a copy
of any proprietary application, and it contains no real customer, facility,
cluster, vendor or infrastructure data.

## What it demonstrates

1. **One case, many assets.** A case can describe several machines or shared
   facility assets, with typed components and replacement identities. A node
   name is a lookup hint, never the durable identity of a physical component.
2. **Links, not synchronization.** Provider and manufacturer ticket references
   are curated by a person. Their ticket systems remain authoritative for their
   own state. The demo performs no outbound synchronization.
3. **Explicit ownership.** The case owner, the person who must take the next
   action, and the party currently blocking progress are independent fields.
4. **Verification before closure.** A repair is not finished merely because a
   vendor says it is finished. Closing requires passed verification, a written
   verification summary, and an approved or not-applicable return-to-service
   decision.
5. **Safe concurrent editing.** Create requests are idempotent. Updates use an
   optimistic revision check, so one editor cannot silently overwrite another.
6. **Reconciliation hints.** Active cases that share the same
   `(system, provider, ticket ID)` produce a visible warning. The demo does not
   claim global uniqueness or automatic reconciliation.
7. **Recurrence without rewriting history.** A related case starts a new triage
   record linked to the earlier one, preserving identity and links while
   resetting work, verification and events.
8. **Optional Slack snapshots.** A separate companion posts a narrow case card
   on demand and refreshes it through the read API. It does not write cases,
   synchronize tickets or change the core lifecycle.

## Deliberate non-goals

- No customer or vendor accounts, submissions or shared/public case links.
- No outbound provider, manufacturer, inventory or follow-up-system calls. The core server makes no chat calls; the optional companion sends narrow Slack snapshots only on demand.
- No cordon, drain, reboot or other infrastructure mutation.
- No shipping labels, carrier tracking, warranty, billing or SLA calculations.
- No diagnostic-log storage; only evidence links.
- No production authentication or deployment claim. The demo binds to localhost
  and uses a clearly labelled synthetic actor header, not real authentication.

## Architecture

The reference implementation stays small enough to read in an afternoon:

```
Static web UI  ──HTTP/JSON──>  Go API  ──transactions──>  SQLite file
                                │
Slack companion ──loopback GET────┤
                                ├── domain validation and closure rules
                                ├── idempotency and revision checks
                                └── server-owned event history
```

- **Go API:** standard `net/http` server and `database/sql`, with a pure-Go
  SQLite driver selected and pinned during implementation. No web framework.
- **SQLite:** one local file, foreign keys and WAL mode enabled. All writes use
  transactions. Migrations run from embedded SQL.
- **Static UI:** HTML, CSS and browser JavaScript only. No package manager,
  frontend framework, build step or third-party browser assets.
- **Slack companion:** a separate same-host process using Socket Mode, a narrow
  response DTO, team/channel/user allowlists, a bounded queue and one worker.
  Slack failures have explicit unknown outcomes; there are no ledger writes.
- **Diagrams:** original SVG documents, also exported to PNG with the locally
  installed Chromium browser. They describe only this generic architecture.

## Domain model

A `Case` contains:

- `id`, `summary`, `description`, `site`, `contractingProvider`, `siteOperator`
- `assets[]`: facility, machine hint, provider asset ID, chassis serial, system
  UUID, and `components[]` (kind, slot, PCI address, serial, UUID, replacement
  serial and replacement UUID)
- `externalRefs[]`: system, provider, ticket ID, optional HTTPS URL, role and
  human-recorded raw status
- `owner`, `nextAction`, `nextActionOwner`, `nextActionDueAt`
- `requestedAction`, `completedAction`, optional maintenance start and end
- `phase`: `triage`, `provider_engaged`, `maintenance_scheduled`,
  `repair_complete`, `verification`, `closed`
- `blockedOn`: `none`, `operator`, `customer`, `provider`, `manufacturer`
- `verificationStatus`: `pending`, `passed`, `failed`
- `verificationSummary`
- `returnToServiceStatus`: `pending`, `approved`, `rejected`, `not_applicable`
- `relatedCaseIds[]`
- `revision`, `createdAt`, `updatedAt`
- `events[]`: at most the latest 100 server-owned time, actor, type and summary
  entries. This is recent operational history, not a complete audit log.

The revision increases on every meaningful update. A no-op update does not
write or create an event.

## HTTP API

All request and response bodies are JSON. Errors use a consistent object with
`code` and `message` fields.

| Method and path | Behaviour |
|---|---|
| `POST /v1/cases` | Create with an `Idempotency-Key` header |
| `GET /v1/cases` | Filter and return a bounded page plus `asOf` and duplicate warnings |
| `GET /v1/cases/{id}` | Return one case and its recent events |
| `PUT /v1/cases/{id}` | Replace the editable fields with `If-Match: <revision>` |
| `POST /v1/cases/{id}/related` | Create a linked triage case |

List filters support phase, blocked party, site, provider, owner and an
`active`, `overdue`, `closed` or `all` view. Overdue means an open case whose
next-action due time is before the server's `asOf`; browser time is never used.
Pagination is bounded and ordered by creation time then ID, with an opaque
cursor that binds the filters and comparison time.

There are deliberately no delete, watch or synchronization endpoints.

## Write rules

### Idempotent create

The server canonicalizes the original create request and stores its hash with
the idempotency key. Repeating the key with the same request returns the
original case without another event. Reusing it with a different request fails
with `409 Conflict`.

### Optimistic update

The update must carry the revision read by the editor. A mismatch returns
`409 Conflict` and changes nothing. The UI preserves the local draft and offers
an explicit "Load latest" action; it never silently retries.

### Lifecycle

The normal progression is triage, provider engagement, scheduled maintenance,
repair completion, verification, then closure. Verification failure or return
to service rejection leaves the case active. A changed closed case is rejected;
recurrence uses the related-case endpoint instead.

### Validation

Required identities are checked before storage. External links must use HTTPS
without credentials, query strings or fragments. External text is rendered as
text, never embedded markup or instructions. Empty and duplicate references are
rejected within a single case.

## User interface

The static UI provides:

- an active queue with view and ownership/site/provider filters;
- duplicate-reference and overdue indicators;
- a create form that supports multiple assets and components;
- a case detail view with work, replacement identities and event history;
- an edit form with revision conflict preservation and explicit latest reload;
- closure validation errors that show the server’s actionable message;
- a related-case action that demonstrates which fields reset.

All records shown by the UI and seeded by the demo are obviously synthetic:
`example facility`, `example vendor`, `ticket-1001`, and similar placeholders.

## Testing and acceptance

1. Domain tests for validation, closure rules, related-case reset and duplicate
   reference detection.
2. API integration tests against a temporary SQLite database: create replay,
   conflicting idempotency keys, revision conflicts, no-op updates, filtering,
   pagination, overdue boundaries and closed read-only behaviour.
3. Concurrent-writer tests proving that only one revision update succeeds.
4. Slack bridge tests using the real ledger handler, temporary SQLite and fake
   Slack adapters, plus adapter tests against a fake Slack HTTP endpoint.
5. UI logic tests where useful without introducing a dependency.
6. A real Chromium walkthrough of create, filter, edit, rejected close,
   verified close and related recurrence, with screenshots and no console or
   request errors.
7. `go test ./...`, `go vet ./...`, race-enabled tests and reproducible builds.
8. A disclosure scan covering file contents, commit messages, issue/PR text and
   generated assets before publication.

## Repository contents

The intended public repository contains:

- `README.md`: the idea, quick start, screenshots and limitations
- `LICENSE`: MIT
- `docs/concept.md`: the problem and model in plain language
- `docs/design.md`: this design
- `docs/disclosure.md`: data and publication rules
- `docs/slack.md`: optional Slack companion setup and limitations
- `cmd/repair-ledger/`: the API server
- `cmd/repair-ledger-slack/`: the optional Slack companion
- `internal/`: domain, storage, HTTP and Slack bridge packages
- `web/`: static UI
- `diagrams/`: original architecture and lifecycle SVG/PNG files
- `examples/`: synthetic seed data and API examples
- `.github/workflows/ci.yml`: tests, vet, race checks and disclosure scan

No issue or pull request will name any real organization, facility, customer,
vendor, internal URL, credential or proprietary implementation.

## Publication boundary

Implementation and review happen locally first. After the independent pre-push
review, the project may be pushed to a **private** GitHub repository for hosted
review. The private repository has the same disclosure rules as the eventual
public one and includes the MIT license from the start. Before changing that
repository to public, a reviewer must approve:

1. the complete file list and git diff;
2. the README, concept paper and diagrams;
3. the disclosure scan results;
4. the test results and browser evidence;
5. the repository name, owner, visibility and MIT license.

Nothing is made public merely because the implementation works or because the
private review repository exists. Public visibility requires a separate,
explicit human approval.
