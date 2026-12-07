# Repair Ledger

A small, independent reference application for tracking physical hardware repairs from triage through independent verification and return to service.

It is designed for GPU and neocloud operators, but the case model is deliberately generic: accelerator nodes, chassis, shared fabric, switches and facility equipment all use the same case record. The core has no vendor-specific workflow, cloud integration or company assumption; an optional Slack companion is separate.

![Repair Ledger active queue with duplicate-ticket and overdue signals](diagrams/demo-queue.png)

![Repair Ledger architecture](diagrams/architecture.png)

## Why

A repair often spans several assets and several ticket systems. A vendor saying "done" does not prove that the hardware is healthy. Repair Ledger keeps one durable case while preserving these distinctions:

- many assets and replacement identities per case;
- curated external ticket links, with no synchronization;
- separate case owner, next-action owner and blocking party;
- duplicate-ticket warnings for human review;
- idempotent creation and optimistic revisions;
- passed verification plus a return-to-service decision before closure;
- linked recurrence without rewriting a closed case.

Read [the concept and public industry references](docs/concept.md).

## Run locally

Prerequisites: Go 1.26 or newer. SQLite is provided by a pinned pure-Go driver; CGO and a separate database server are not needed.

```sh
go run ./cmd/repair-ledger
```

Open <http://127.0.0.1:8080>. The server accepts only loopback listen addresses. On an empty database it loads four visibly synthetic scenarios from `examples/seed.json`.

Options:

```sh
go run ./cmd/repair-ledger \
  -addr 127.0.0.1:8080 \
  -db repair-ledger.db \
  -seed examples/seed.json
```

Use `-seed ''` to start without sample records. Existing databases are not reseeded. The database is local state, so remove or choose a different demo database when you want a fresh start.

### API example

With the server running, use the supplied loopback-only client script:

```sh
examples/api.sh
```

The script sends `examples/create.json` with a stable `Idempotency-Key`, then lists the resulting active case. Repeating it replays the original create instead of making a duplicate.

The API exposes exactly these case operations:

| Method | Path | Purpose |
|---|---|---|
| `POST` | `/v1/cases` | Create with `Idempotency-Key` |
| `GET` | `/v1/cases` | Filter and paginate with server-time overdue comparisons |
| `GET` | `/v1/cases/{id}` | Read a case and recent events |
| `PUT` | `/v1/cases/{id}` | Replace editable fields with `If-Match: <revision>` |
| `POST` | `/v1/cases/{id}/related` | Create linked triage with reset work and verification |

Writes require `X-Demo-Actor`. **This header is only a synthetic event label, not authentication.** Do not expose this demo to other users or networks.

### Optional Slack case cards

The separate `repair-ledger-slack` companion posts a narrow case snapshot on demand and refreshes it on request. It uses Slack Socket Mode and the loopback read API, with no public callback endpoint or ledger writes. See [Slack setup and limitations](docs/slack.md).

## Verification

```sh
go vet ./...
go test ./...
go test -race ./...
go build ./cmd/repair-ledger
go build ./cmd/repair-ledger-slack
node --test web/logic.test.mjs
scripts/check-disclosure.sh
```

Node.js is needed only for the browser-logic tests. The application itself has no frontend package manager, build step or third-party browser assets.

## Lifecycle

![Repair case lifecycle](diagrams/lifecycle.png)

The normal sequence is triage → provider engaged → maintenance scheduled → repair complete → verification → closed. Failed verification or rejected return to service leaves the case active. Closed cases cannot be edited; a related case starts a new triage record with identity and ticket links preserved, while work, replacement identities and verification reset.

## Scope and limitations

- No provider, manufacturer, inventory or ticket-system synchronization. The optional Slack companion posts narrow snapshots only on demand, with no background chat synchronization.
- No cordon, drain, reboot, provisioning or other infrastructure mutation.
- No customer portal, shared case links, production authentication or deployment claim.
- No diagnostic-log storage, shipping, warranty, billing or SLA calculation.
- Recent operational history is capped at the latest 100 events per case; it is not a complete audit log.
- Verification is case-level in this small demo. A production system may need per-asset verification and stronger access control.

All bundled records are synthetic and use reserved `.example` hostnames. Do not commit real operational data; see [the disclosure rules](docs/disclosure.md).

## License

MIT. See [LICENSE](LICENSE).
