# Distributed Runtime Roadmap

## Goal

Xallet should treat every paired Main or Sync peer as a possible runtime placement,
while preserving local-first execution and explicit user authority. A service
definition remains portable YAML. A workload is a UUID-addressed runtime
instance placed on one host. Peers exchange desired and observed state through
the entity control plane rather than invoking an OCI engine directly.

## Current foundation

The backend already has:

- signed peer identities, Node/Peer topology, pairing, trust, capabilities, and endpoints;
- signed control-plane replication with cursors and conflict resolution;
- grants, approvals, audited deliveries, retries, and execution leases;
- Docker, Podman, Apple Container, and custom OCI engine adapters;
- engine probing, placement constraints, desired-state reconciliation,
  replicas, health checks, networks, volumes, secrets, resources, and rolling
  replacement;
- client-owned Nearby transports that can advertise link-node capabilities.

The current implementation connects the peer graph to the host-local container
controller through replicated engine inventories, durable placement records,
signed remote desired-state commands, and capability-backed workload
endpoints. The OCI engine itself remains private to the selected host.

Runtime inventories now describe provider health and the XRI/XNI/XSI
interfaces exposed by each engine. Pocket gateway routes also publish durable
route leases with source/target node identity, revision, ports, expiry, and
replication events. These leases are the handoff point for future cross-host
route drivers; they do not grant peers direct access to a provider engine.

## Principles

1. The YAML service `id` identifies a definition; `workloadId` identifies a
   runtime instance.
2. Peers never receive direct Docker or Podman access. They submit desired
   state to the target `xalletd`.
3. Placement requires a paired or trusted Main or Sync peer and compatible engine
   capabilities. Starting, stopping, reading logs, or executing on a different
   host requires an explicit workload grant.
4. Secrets remain on the selected host. Replication carries secret references,
   never resolved values.
5. Every deployment, placement decision, endpoint publication, approval, and
   lifecycle transition is auditable and idempotent.
6. Entity-visible endpoints require an advertised address and secure transport;
   loopback addresses are never presented as remotely reachable.
7. A service replica is scheduled as a UUID-addressed Pocket. The Pocket is the
   host placement and attachment boundary; XRI, XNI, and XSI keep runtime,
   networking, and storage adapters replaceable.

The Pocket and interface architecture is specified in
[Pockets and Runtime Interfaces](pockets-runtime-interfaces.md). Current
application instances are the migration source for Pocket records; the new
resource must preserve existing workload UUIDs, placement grants, gateway
routes, and logical-volume identity.

## Delivery phases

### Phase 1 — durable peer operations

- Keep Nearby discovery, bootstrap credentials, file selection, listeners, and
  byte streams inside link-node clients.
- Route only authorized transfer intents to temporary
  `nearby.file.send`/`nearby.file.receive` node capability endpoints.
- Persist safe transfer status and audit metadata, never file contents or
  bootstrap secrets.
- Persist unexpired pairing tokens so a daemon restart does not invalidate an
  active pairing flow.
- Continue requiring signed pairing claims and peer-role/entity validation.

### Phase 2 — workload endpoint publication

- Add an optional capability to declared workload endpoints.
- Register running, published HTTP endpoints against the local runtime Node.
- Disable their node endpoint records when the workload stops.
- Replicate endpoint records through the existing signed replication stream.
- Require `XALLET_ADVERTISE_HOST` for entity-visible endpoints.

Only endpoints that explicitly declare `capability` are published. A raw
container port is not assumed to understand Xallet delivery envelopes.

### Phase 3 — distributed inventory and placement

- Replicate host engine inventory, capacity, supported platforms, and runtime
  limitations.
- Add a placement record containing workload UUID, definition ID, revision,
  target node, desired state, and an idempotency key.
- Select only trusted Main or Sync peers satisfying engine and capability requirements.
- Require approval when a placement leaves the initiating device unless a
  standing grant allows it.

The first Phase 3 increment is available:

- `PUT /api/inventories/local` probes and publishes the local host;
- `GET /api/inventories` returns entity-wide replicated inventories;
- `PUT /api/workloads/{workloadId}/placement` selects a trusted compatible
  host, optionally constrained with `{"preferredNodeId":"..."}`;
- `GET /api/workloads/{workloadId}/placement` returns the durable placement.

Inventories older than two minutes are excluded from new placement decisions.
Placement records are revisioned, audited, and replicated. Planning does not
implicitly start a workload: the caller must explicitly use the signed Phase 4
dispatch operation.

### Phase 4 — remote lifecycle

- Add a signed host capability endpoint for plan, deploy, observe, logs, exec,
  stop, and remove operations.
- Replicate workload desired/observed state and revisions.
- Recover interrupted operations through idempotent reconciliation.
- Support rescheduling after a host becomes unavailable; do not call this live
  migration until stateful volume movement exists.

The remote request will carry the workload UUID, service definition ID,
placement revision, desired state, resolved engine ID, manifest fingerprint,
and idempotency key. The target host must independently validate entity
membership, trust, placement revision, engine compatibility, and authorization
before storing desired state. Engine commands remain private to the target
`xalletd`.

The target-side acceptance boundary is now implemented at
`POST /api/remote-workloads`. It requires:

- a UUID workload ID and current placement revision;
- a `running` or `stopped` desired state;
- a unique idempotency key;
- an Ed25519 signature from a paired/trusted host in the entity;
- the entity coordinator as signer when one is configured, and a coordinator
  before execution when multiple trusted hosts exist;
- a placement targeting the receiving node;
- the matching local service definition and selected OCI engine.

Accepted commands are durable and audited; exact signed retries return the
original record, while reuse of an idempotency key for different intent is
rejected. The target registers the placed workload UUID separately from the
portable service ID, pins the selected engine, records desired state, and wakes
the normal host reconciler. The remote endpoint never calls an OCI CLI
directly.

When a host publishes its runtime inventory, it also advertises
`runtime.workload.control` and `sync.control` at its configured
`XALLET_ADVERTISE_URL`. A configured daemon publishes these automatically
during startup, refreshes the inventory every minute, and also refreshes it on
engine probe/list operations.
`POST /api/workloads/{workloadId}/placement/dispatch` accepts
`{"desiredStatus":"running"}` or `{"desiredStatus":"stopped"}`, signs a
revision-bound idempotent command, and sends it to that selected endpoint.
Transport failures are safe to retry because the target stores and returns the
original accepted command.

The implemented authorization and observation package adds:

- `POST /api/workload-grants` for service/action/target-scoped standing grants;
- `GET /api/workload-approvals` and
  `POST /api/workload-approvals/{id}/approve|reject`;
- replicated desired, observed, message, and health state at
  `GET /api/workloads/{workloadId}/observations`;
- approved, signed, audited, single-use remote log reads at
  `POST /api/workloads/{workloadId}/placement/logs`;
- renewable target-host workload leases; and
- conservative failover planning at
  `POST /api/workloads/{workloadId}/placement/failover`.

Failover is rejected until the current lease has expired and both its workload
observation and host inventory are stale. This prevents a transient replication
delay from creating a duplicate provider session.

Cross-host replica sets are created with
`POST /api/workloads/{workloadId}/replicas` and `{"replicas":3}`. Each member
gets a separate runtime UUID, one local container replica, and a placement on a
distinct compatible host. The response contains the child workload UUIDs;
their existing placement dispatch endpoints retain the same grant and approval
rules. Scale-down remains explicit so stateful workloads are never deleted
implicitly.

### Phase 5 — entity networking

- Introduce an entity ingress/router workload.
- Resolve entity-visible service names to healthy workload endpoints.
- Add TLS certificate lifecycle, load balancing, health-aware routing, and
  policy enforcement.
- Keep fixed host ports a local-only escape hatch.

The first ingress implementation is available through `POST /api/ingress`.
Each declaration maps `/ingress/{ingressId}` to one declared workload
capability. The proxy round-robins across trusted endpoints whose replicated
observation is fresh and running, and excludes unhealthy endpoints.

`tls: required` rejects plaintext ingress traffic. `xalletd` terminates TLS
when both `XALLET_TLS_CERT_FILE` and `XALLET_TLS_KEY_FILE` are configured, and
defaults its advertised control URL to HTTPS in that mode. Automated ACME
issuance and wildcard entity DNS are separate Organizer Package work; the
ownership and IPC boundary is documented in
`doc/ingress-provider-boundary.md`. Stateful volume movement already has an
explicit snapshot/handoff/import/restore/placement-move workflow. Automatic
live-volume migration and automatic failover remain out of scope.

### Phase 6 — discovery and key protection

- Add opt-in mDNS discovery for local `xalletd` hosts; use QR/manual bootstrap
  across network boundaries. BLE discovery can follow where platform support
  justifies it.
- Move node private keys behind platform providers such as macOS Keychain,
  Windows CNG/DPAPI, Linux Secret Service/TPM, and mobile secure enclaves.
- Store only provider references in normal runtime state.

## Nearby backend contract

Nearby uses the existing node, endpoint, grant, route, delivery, and audit APIs.
A client registers a temporary node endpoint for `nearby.file.send` or
`nearby.file.receive`; disabling that endpoint immediately removes it from
route selection. The delivery envelope contains authorization and transfer
intent metadata only. The selected link client negotiates and performs the
direct transfer.
