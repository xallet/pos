# ADR 0002: Xallet builds on CTX for generic graph and process mechanics

Status: accepted — Computer graph integration complete; Package process
supervisor migration gated by the requirements below

Date: 2026-09-28

## Context

Xallet owns a product-specific graph: Computers expose Packages, Packs, and
Packets; Pockets express desired work; the Kernel decides identity, trust,
permissions, approvals, placement, and audit. The repository also contained
generic graph-storage and process-lifecycle machinery. Those mechanics are not
Xallet product semantics and should be reusable by other systems.

CTX now provides public Go libraries for a generic namespaced directed graph
and local process supervision. Xallet should compose those libraries rather
than maintain another generic implementation or communicate with CTX through
HTTP.

## Decision

### CTX is an embedded library substrate

Xallet pins the CTX Go module and imports its public packages. CTX is not a
daemon, peer, Package, platform extension, provider, or public interface. It
does not receive an Entity identity or grant merely because Xallet imports it.
`xalletd` remains a reference distribution that hosts the composed Xallet and
CTX libraries.

The ownership boundary is:

| Xallet owns | CTX owns |
| --- | --- |
| Package roles and Package/Pack/Packet identities | Generic vertices and edges |
| Allowed Xallet relationship meanings | Namespaces, schema callback execution, and bounded queries |
| Entity, Profile, Identity, peers, permissions, approvals, and audit | Atomic graph transactions, revisions, idempotency, cursors, snapshots, and watches |
| Observation privacy and provenance policy | Generic provenance fields and secret-like attribute rejection |
| Pocket reconciliation and placement decisions | Generic local process lifecycle mechanics after Xallet admission |

The Xallet adapter lives in `backend/kernel/ctxgraph`. It registers the
`xallet.computer` CTX namespace and rejects any transaction that cannot be
decoded and validated as a Xallet Kernel graph. CTX therefore never invents
Xallet meaning, while Xallet no longer implements generic revision and change
stream behavior.

### Computer graphs use CTX now

Every accepted Computer observation is projected into CTX as:

- a Computer marker;
- Package vertices;
- Worker Pack vertices;
- Container Pack vertices;
- Packet vertices; and
- Xallet relationship edges.

The current normalized inventory record remains temporarily as the envelope
for non-graph observations such as engine readiness, installation evidence,
guest Computer metadata, and display probes. Graph reads overlay the semantic
Package/Pack/Packet membership and relationships from CTX. Runtime-only
metadata is joined by stable identity. Existing inventory envelopes hydrate or
repair CTX during startup, including recovery from a stop between the two
durable writes.

CTX state is stored beside the selected Xallet state file as
`computer-graph.ctx.json`. In-memory Xallet stores use an in-memory CTX store.
Interface and Transport extensions can consume bounded snapshots, changes, or
resumable watches through the Control Plane; those methods provide data, not
authorization.

### Process supervision migrates only when the substrate is sufficient

CTX is the target owner for generic Package process handles, restart/backoff,
health, and endpoint/connection lifecycle. Xallet retains Package admission,
Host Broker enforcement, protocol handshakes, generation fencing, and semantic
state projection.

The existing Xallet Package host must not be replaced by the current CTX
supervisor until CTX provides and tests all of the following:

1. restart recovery through reattachment or an explicit lease/orphan policy;
2. process-tree termination and platform resource/isolation controls;
3. verified artifact checksums before execution;
4. a secret-safe output policy that cannot persist resolved secrets;
5. health semantics that cannot report a stopped or crashed process healthy;
6. endpoint readiness and protocol-handshake hooks needed by Xallet Package
   IPC; and
7. bounded retention or compaction for durable supervisor graph history.

Until then, Xallet's current host remains the production process adapter. New
generic lifecycle behavior should be implemented in CTX first and consumed
through a narrow Xallet adapter; it must not be added as another permanent
supervisor in `backend/internal/runtime`.

## Consequences

- Xallet becomes a semantic and policy layer over reusable CTX mechanics.
- CTX remains independent of Xallet types and cannot grant authority.
- Computer graph consumers gain atomic revisions, cursors, and watch streams.
- The transitional observation envelope and CTX graph are repaired
  deterministically at startup, but they are not one cross-store transaction.
- Full Package-process extraction remains measurable work with explicit safety
  gates rather than an ambiguous duplicate implementation.

## Verification

Tests cover semantic round trips, multiple Computers in one namespace, stale
fact removal, CTX revision conflicts and idempotent replay, rejection of
foreign kinds, durable restart recovery, and preservation of runtime-only
installation relationships.
