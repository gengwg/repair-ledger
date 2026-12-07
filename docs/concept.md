# The repair-case idea

## A repair is an operational history, not a ticket number

GPU and neocloud operators coordinate accelerators, chassis, high-speed fabric, switches and facility equipment. A single root cause can affect several machines, while a single machine can move between an operator, a contracting provider, a site operator and a manufacturer.

A node name is useful for finding a machine, but it is not the durable identity of a component that may be replaced. External ticket state is useful too, but it is not independent proof that a repair worked.

Repair Ledger therefore places one case at the center:

1. Record every affected asset and durable component identity.
2. Link the external tickets without claiming to synchronize their systems.
3. Name the case owner, next-action owner and blocking party separately.
4. Keep requested work, completed work and verification as different facts.
5. Require passed verification and an explicit return-to-service decision before closure.
6. Start a linked triage case for recurrence instead of rewriting a closed case.

The model is generic. It does not prescribe a GPU vendor, cloud provider, ticketing product or company process.

## Informed by public practice

The following public documentation was independently reviewed on **2 December 2026**. The left-hand observations belong to their publishers; the right-hand decisions are specific to this project. No affiliation, endorsement, interoperability or reliability claim is implied.

| Publicly documented practice | Source | Repair Ledger design decision |
|---|---|---|
| Lambda records remediation actions in an incident, distinguishes action execution from `NodeReady`, escalates failed actions and closes on recovered health. | [Lambda’s Managed Kubernetes auto-remediation system](https://docs.lambda.ai/managed-kubernetes/auto-remediation) | Completed work and verified health remain separate. This demo uses human-recorded verification; it does not automate remediation or infrastructure state. |
| Crusoe describes recurring "lemon nodes", correlated multi-node failures and live circuit breakers for anomalous remediation. Its systematic lemon-node detection appears in the roadmap section, not as a claimed live capability. | [AutoClusters: Minimizing the impact of hardware failures in large GPU clusters](https://www.crusoe.ai/resources/blog/autoclusters-minimizing-hardware-failures-in-large-gpu-clusters) | Stable identities and related-case links preserve recurrence history. Multi-asset cases leave room for correlated work. No automatic replacement is attempted. |
| NVIDIA lists configuration, problem description, debug steps, logs and diagnostic output as useful escalation evidence; its field diagnostic is usually required before its RMA process. | [NVIDIA GPU Node Triage](https://docs.nvidia.com/deploy/gpu-debug-guidelines/latest/gpu-node-triage.html) | Cases retain descriptions, actions and curated evidence/ticket references. The demo deliberately stores no diagnostic logs and imposes no vendor-specific RMA rule. |
| AlgaPSA supports typed origin, mirror and reference relationships; its documentation explicitly says adding a link does not synchronize records. | [Link Tickets to GitHub, Jira, and Other External Systems](https://www.nineminds.com/documentation/ticket-external-system-links) | External references are person-curated links. Each external system remains authoritative for its own state. |
| Sanka Desk supports idempotency keys, conflict on changed key reuse, external references, evidence-backed provisional resolution and requester confirmation. | [Sanka Desk IT Ticket API reference](https://sanka.com/docs/api-reference/desk-tickets/) | Create uses the same retry/conflict safety pattern. Closure here requires independent technical verification and a return decision, which is not the same as requester confirmation. |
| Shoreline Wind lists candidate duplicate work orders for review and lets a person cancel or proceed. Its concurrent-edit documentation describes a conflict dialog and notes that offline edits are an exception. | [Work Order User Guide](https://docs.shorelinewind.com/work-orders-user-guide) and [Editing the same record at the same time](https://docs.shorelinewind.com/editing-the-same-record-at-the-same-time) | Duplicate tickets warn without automatic merge or rejection. Stale updates never silently overwrite; the UI preserves the draft and requires an explicit latest reload. There is no offline-edit mode. |
| A practitioner article describes Maximo multi-asset work orders, per-asset progress and inspections, follow-up work orders, and cross-site work orders with suitable permissions. | [Using Multi-Asset & Locations in Maximo Mobile](https://community.ibm.com/community/user/blogs/vishal-brahmbhatt/2026/08/05/multi-asset-locations-in-maximo-mobile) | One case can span multiple assets. This small demo does not claim Maximo-compatible behavior or per-asset progress/inspection; those are possible production extensions. This is a community article, not formal product documentation. |

### Existing products and the intended distinction

Maintenance, ITSM and GPU-operations products already implement important parts of this model. A bounded review of the public sources above did not identify one product documenting the same complete combination and semantics. That is **not** a claim that no such product exists, and Repair Ledger does not claim to be first or only.

The intended distinction is the composition: multi-asset repair history, non-synchronizing ticket references, duplicate review, retry-safe creation, revision-safe editing, independent verification before closure, and linked failure recurrence. It is a design hypothesis that operators can evaluate, not a market or standards claim.

## Why links instead of synchronization?

A provider ticket, a manufacturer RMA and an internal repair record have different owners and lifecycle rules. Synchronizing them can create false confidence and dangerous loops: one system marks work complete, another marks hardware healthy, and a third acts on that assumption.

This demo records a human-reviewed status next to each external link. The raw status is text, not a machine assertion. No background process calls the external ticket system. The optional Slack companion is separate and posts narrow case snapshots only on demand; it does not synchronize ticket state.

## Why optimistic revisions?

A repair case can be open for days and edited by multiple coordinators. Silent last-write-wins behavior loses maintenance windows, replacement serials and verification evidence.

Every meaningful update advances a numeric revision. `If-Match` pins the update to the revision the editor read. A conflict changes nothing. The browser keeps the local draft and offers **Load latest**; it never retries or overwrites silently.

## Why related recurrence?

Reopening a closed case destroys the meaning of its earlier verification. A related case preserves the old history and physical/ticket identity while starting with:

- triage phase and no blocking party;
- a new next action and no due or maintenance times;
- no requested/completed work or verification decision;
- no replacement serial or UUID from the previous repair.

The old case is not modified. Relations are stored separately and are visible from both records.

## What this demo deliberately cannot do

It has no production authentication or deployment, external synchronization, infrastructure mutation, deletion API or complete audit log. It binds to loopback and labels writes with a synthetic actor. The optional same-host Slack companion has team/channel/user allowlists but no per-case ACL; every channel member can read its posted snapshots. Its purpose is to make the repair-case model concrete enough to test and discuss, not to claim production readiness.
