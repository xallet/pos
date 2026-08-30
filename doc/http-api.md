# Xallet HTTP API (legacy and implementation reference)

For new clients, use the product-level [Xallet API v1](http-api-v1.md) at
`/v1`. This document records the current `/api` implementation and compatibility
surface while it is retired deliberately; it is not the recommended starting
point for a desktop, agent, browser, mobile, or CLI client.

The compatibility surface is supplied by the built-in `xallet-api-legacy`
interface plugin. `xalletd` enables it alongside `xallet-api-v1` by default so
existing clients continue to work. An embedded or purpose-built host can choose
its interface plugins before routing and omit this legacy surface entirely;
core still owns the listener, TLS, authentication, CORS, approval, and audit
boundaries.

`xalletd` is Xallet's local Computer runtime. The desktop app is one client of
this API; it is not the API's owner. A CLI, mobile client, browser link, or
another trusted Xallet Computer can use the same contract.

This reference describes the current `v1alpha1` HTTP surface. It is an
implementation reference while the stable public API is being shaped: clients
should discover a node first and should tolerate additional JSON fields.

## Connection and security

By default the daemon listens at `http://127.0.0.1:8090`.

```sh
export XALLET_URL=http://127.0.0.1:8090
curl "$XALLET_URL/api/discovery"
```

Binding beyond loopback (`XALLET_BIND`) requires `XALLET_ADMIN_TOKEN`. Send it
to control-plane endpoints as a bearer token:

```sh
curl -H "Authorization: Bearer $XALLET_ADMIN_TOKEN" "$XALLET_URL/api/entity"
```

Remote Computers should use HTTPS and advertise their public control URL with
`XALLET_ADVERTISE_URL`. Credentials, provider sessions, local paths, process
details, engine sockets, and raw VM details are deliberately not returned in
Computer inventory or peer replication.

All request and response bodies are JSON unless the endpoint documents a media
response. Successful deletion returns `204 No Content`. Errors currently use a
plain-text body with the appropriate HTTP status; clients must not parse error
text as a programmatic contract.

## First use: create the Entity

An **Entity** is the person's or organization's ownership boundary. It comes
before accounts, paired devices, Pockets, and Loads. It is not a running
application.

```sh
curl -X PUT "$XALLET_URL/api/entity" \
  -H 'Content-Type: application/json' \
  -d '{
    "id": "webong",
    "displayName": "Webong’s Xallet"
  }'
```

Use a stable ID: a host is authoritative for one Entity only. On the first
save, omit `coordinatorNodeId`. The local Computer is registered when its
inventory is published; it can then be selected as the delivery coordinator.

```sh
# Observe the local Computer and create/update its Entity membership.
curl -X POST "$XALLET_URL/api/engines/probe"

curl "$XALLET_URL/api/entity"
curl "$XALLET_URL/api/identity"
curl "$XALLET_URL/api/computers"
```

## API map

### Discover and monitor a Computer

| Method | Path | Purpose |
| --- | --- | --- |
| `GET` | `/healthz` | Liveness check. |
| `GET` | `/.well-known/xallet-node` | Node discovery document. |
| `GET` | `/api/discovery` | Discovery document, including advertised capabilities and key endpoint paths. |
| `GET` | `/api/identity` | Local node identity; never includes its private key. |
| `GET` | `/api/hosts` | Runtime host targets available to this daemon. |
| `GET` | `/api/catalog` | Loaded service catalog. |
| `GET` | `/api/registry/services` | Services resolved from configured registry sources. |
| `GET` | `/api/registry/plugins` | Installed/available plugin metadata. |
| `GET` | `/api/computers` | Privacy-safe Computer monitor records for the Entity. |
| `GET` | `/api/inventories` | Replicated Computer runtime inventories. |
| `PUT` | `/api/inventories/local` | Refresh and publish the local Computer inventory. |
| `GET` | `/api/runtime/providers` | Runtimes/providers Xallet can select on this Computer. |
| `GET` | `/api/engines` | OCI engine inventory and health. |
| `POST` | `/api/engines/probe` | Refresh engine and Computer inventory, then wake reconciliation. |
| `POST` | `/api/engines/{engineId}/login` | Authenticate a supported OCI engine to a registry. |
| `GET` | `/api/engines/{engineId}/events` | Read engine events; accepts `since` and `until`. |

The intended normal-user use of these endpoints is monitoring: a client should
explain what is installed, available, blocked, or unhealthy without exposing
or taking control of unrelated operating-system processes.

The legacy runtime observation endpoints are implemented by the Runtime HTTP
Interface Package. `xalletd` supplies normalized, privacy-safe inventory,
provider, route-lease, and OCI-engine views through narrow sources; it keeps
probing, reconciliation, route derivation, persistence, and gateway admission
behind the kernel boundary.

### Entity, Computers, and pairing

| Method | Path | Purpose |
| --- | --- | --- |
| `GET`, `PUT` | `/api/entity` | Read or establish the one Entity this Computer serves. |
| `GET`, `POST` | `/api/nodes` | List or register Entity peers and their Node topology. |
| `GET`, `PATCH` | `/api/nodes/{nodeId}` | Read or update a peer record. |
| `GET`, `POST` | `/api/nodes/{nodeId}/endpoints` | Manage capability endpoints for a node. |
| `GET` | `/api/nodes/{nodeId}/loads` | Show safe Load views materialized on a Computer. |
| `POST` | `/api/pairing/tokens` | Create a time-limited pairing token for allowed peer roles. |
| `POST` | `/api/pairing/claim` | Claim a pairing token using a signed peer record. |
| `POST` | `/api/nodes/{nodeId}/computer/guests/{guestId}/enrollment` | Create guest-Computer enrollment material. |
| `POST` | `/api/nodes/{nodeId}/computer/guests/{guestId}/inventory` | Submit a signed guest-Computer inventory. |
| `GET` | `/api/sync/events` | Read local node/control events for a sync client. |
| `GET`, `POST` | `/api/replication/events` | Signed pull/push protocol between trusted Xallet nodes. |
| `GET` | `/api/replication/peers` | Peer replication health and cursors. |

Pairing is how another Computer Node or Link peer joins an existing Entity. It
is not how a user creates a second Entity. Pairing requests use
`allowedPeerRoles`; a signed claim contains `nodeKind`, `peerRole`, and
`parentNodeId`. Retired `role`, `roles`, and `allowedRoles` fields are rejected.

### Provider identity, consent, and routing

| Method | Path | Purpose |
| --- | --- | --- |
| `GET`, `POST` | `/api/account-links` | List or link a provider account to the Entity. |
| `GET`, `PATCH` | `/api/account-links/{accountLinkId}` | Read or update an account link. |
| `GET`, `POST` | `/api/account-links/{accountLinkId}/bindings` | Manage node-local sessions for an account. |
| `GET`, `POST` | `/api/grants` | List or create data/action grants. |
| `GET`, `PATCH` | `/api/grants/{grantId}` | Read or update a grant. |
| `GET`, `POST` | `/api/routes` | List or create event routes. |
| `GET`, `PATCH` | `/api/routes/{routeId}` | Read or update a route. |
| `GET` | `/api/quarantine` | Review provider events that have no known account link. |
| `POST` | `/api/quarantine/{eventId}/link` | Deliberately link a quarantined event's provider account. |
| `GET` | `/api/deliveries` | List pending and completed deliveries. |
| `POST` | `/api/deliveries/{deliveryId}/approve` | Approve a delivery awaiting approval. |
| `POST` | `/api/deliveries/{deliveryId}/reject` | Reject a delivery awaiting approval. |
| `POST` | `/api/deliveries/{deliveryId}/retry` | Retry an eligible delivery. |
| `GET` | `/api/canonical-events` | List deduplicated, adapter-independent events. |
| `GET` | `/api/canonical-events/{contentId}` | Read one event and its retained observations. |
| `GET` | `/api/audit` | Entity audit history. |
| `GET`, `POST` | `/api/ingress` | List or declare an Entity ingress. |
| `GET`, `PATCH`, `DELETE` | `/api/ingress/{ingressId}` | Read, change, or remove an ingress declaration. |
| `*` | `/ingress/{ingressId}/…` | Proxy a declared ingress to a fresh, authorized Load endpoint. |

### Pockets, Items, and Loads

A Pocket is desired personal-computing intent. Its `core` Items describe the
network, storage, and display foundation; executable Items reconcile into live
Loads. See [Pockets and Runtime Interfaces](pockets-runtime-interfaces.md) for
the Pocket YAML/JSON contract.

| Method | Path | Purpose |
| --- | --- | --- |
| `GET`, `POST` | `/api/pockets` | List Pockets or create one from Pocket JSON/YAML. Optional `serviceId` filters the list. |
| `GET`, `PUT` | `/api/pockets/{pocketId}` | Read or replace portable Pocket intent. |
| `GET` | `/api/pockets/{pocketId}/items` | Read Item readiness, dependencies, and runtime state. |
| `GET` | `/api/pockets/{pocketId}/items/{itemId}` | Read one Item. |
| `POST` | `/api/pockets/{pocketId}/items/{itemId}/actions` | Resolve/approve/release/invoke a typed Item use, such as a Link context binding. |
| `GET`, `POST` | `/api/pockets/{pocketId}/items/{itemId}/organizer` | Read an Organizer Item or manage its operation. |
| `POST` | `/api/pockets/{pocketId}/items/{itemId}/organizer/approve` | Approve an Organizer's pending action. |
| `POST` | `/api/pockets/{pocketId}/items/{itemId}/organizer/reject` | Reject it. |
| `GET` | `/api/pockets/{pocketId}/loads` | List Loads materialized from the Pocket. |
| `GET` | `/api/pockets/{pocketId}/route-leases` | List local route leases owned by the Pocket. |
| `GET`, `POST` | `/api/pockets/{pocketId}/grants` | Read/create Pocket-scoped lifecycle grants. |
| `GET`, `POST` | `/api/pockets/{pocketId}/approvals` | Read/create Pocket-scoped approvals. |

For a composed Pocket, `composition.rollout` declares the replacement policy.
The current backend supports `strategy: rolling` and an optional
`progressDeadlineSeconds` from 1 to 86400 (zero or omitted uses the five-minute
default). Optional absolute `maxSurge` and `maxUnavailable` Load limits bound
replacement pressure; the controller runs bounded replica batches. A running
Pocket starts a replacement batch, waits for every member's declared
readiness, then retires the prior revision members. Deadline or readiness
failure triggers cleanup and restores the previous revision; it does not
silently leave a partial rollout active.
| `GET` | `/api/loads` | List all live/known Loads. |
| `GET` | `/api/loads/{loadId}` | Read one Load and its observed state. |
| `GET` | `/api/loads/by-service-id/{serviceId}` | Resolve a Load by service ID. |
| `GET` | `/api/loads/{loadId}/status` | Current reconciliation state. |
| `GET` | `/api/loads/{loadId}/logs` | Local Load logs. |
| `POST` | `/api/loads/{loadId}/exec` | Execute a bounded argument vector in a running local Container Load; remote execution requires a Load grant and approval. |
| `PUT` | `/api/loads/{loadId}/desired` | Set desired status, normally `running` or `stopped`; reconciliation is asynchronous. |
| `POST` | `/api/loads/{loadId}/start`, `/stop`, `/restart` | Request an immediate lifecycle action. |
| `GET` | `/api/loads/{loadId}/placement` | Current placement decision. |
| `GET` | `/api/loads/{loadId}/placement/candidates` | Explain every Computer candidate, chosen runtime, and blocking reason. |
| `POST` | `/api/loads/{loadId}/placement/failover` | Request an authorized failover. |
| `GET` | `/api/loads/{loadId}/observations` | Safe local/peer observations for the Load. |
| `GET`, `POST` | `/api/loads/{loadId}/replicas` | Inspect or set the desired replica count. Scale-down stops each excess Load first; an off-device stop may return `202` with the approval required to continue. |
| `GET`, `POST` | `/api/loads/{loadId}/grants` | Read/create Load-scoped lifecycle grants. |
| `GET`, `POST` | `/api/loads/{loadId}/approvals` | Read/create Load-scoped approvals. |

Placement candidates include a privacy-safe `capacity` summary with requested
resources, observed Computer capacity, aggregate managed usage, and whether
pressure telemetry is known. This makes a blocked decision distinguishable
from stale inventory or an unavailable runtime without exposing host-private
process or engine details.

`POST /api/loads` is reserved for the signed remote lifecycle protocol. The
internal `POST /api/loads/exec` callback is reserved for a signed coordinator
request and is not a shell endpoint. Commands are argument vectors, bounded in
size, bound to the current placement and approval, and protected by a durable
single-use nonce. Output is returned to the requesting client and is not
persisted in Load state or audit records. Remote `stop` is the removal
primitive: it removes the target runtime while retaining the declarative Load
with desired state `stopped`.

General
clients should declare a Pocket or update an existing Load's desired state;
they should not synthesize remote Load commands.

### Storage and display

| Method | Path | Purpose |
| --- | --- | --- |
| `GET` | `/api/volumes` | List compatible managed OCI volumes. |
| `GET`, `DELETE` | `/api/volumes/{volumeId}` | Inspect or remove a compatible managed OCI volume. |
| `GET`, `POST` | `/api/volumes/{volumeId}/snapshots` | List or create a volume snapshot. |
| `POST` | `/api/volumes/{volumeId}/snapshots/{snapshotId}/restore` | Restore a snapshot. |
| `GET`, `POST` | `/api/volumes/{volumeId}/snapshots/{snapshotId}/handoffs` | Inspect or request a signed storage handoff. |
| `DELETE` | `/api/volumes/{volumeId}/snapshots/{snapshotId}/handoffs/{handoffId}` | Cancel a requested handoff. |
| `GET`, `POST` | `/api/disks` | List or create a managed virtual disk. |
| `GET`, `DELETE` | `/api/disks/{diskId}` | Inspect or delete a disk. |
| `GET`, `POST` | `/api/disks/{diskId}/snapshots` | List or create a disk snapshot. |
| `POST` | `/api/disks/{diskId}/snapshots/{snapshotName}` | Restore a named disk snapshot. |
| `POST` | `/api/disks/{diskId}/attach`, `/detach`, `/resize` | Attach, detach, or resize a disk. |
| `GET`, `POST` | `/api/drives` | List or create an external provider drive declaration. |
| `GET`, `DELETE` | `/api/drives/{driveId}` | Inspect or delete a drive declaration. |
| `POST` | `/api/drives/{driveId}/mount`, `/unmount` | Mount or release a granted drive. |
| `POST` | `/api/display/surfaces` | Open a display surface. |
| `GET`, `POST`, `DELETE` | `/api/display/surfaces/{surfaceId}/…` | Capture, send input, inspect, or close a display surface. |
| `GET`, `POST` | `/api/display/viewers` | Create/list authenticated viewer sessions. |
| `GET`, `POST`, `DELETE` | `/api/display/viewers/{viewerId}/…` | Use, signal, or close a viewer session. |
| `GET`, `POST` | `/api/display/sessions` | Manage OCI display sessions. |
| `GET`, `POST`, `DELETE` | `/api/display/sessions/{sessionId}/…` | Inspect/control an OCI display session. |

Display and storage operations are capability and grant-gated. A client should
not treat a raw image, mount path, VNC/RDP endpoint, or provider secret as an
API result.

## Provider event ingestion

Providers and adapters send normalized events through either endpoint:

```sh
curl -X POST "$XALLET_URL/api/adapters/telegram/events" \
  -H 'Content-Type: application/json' \
  -d '{
    "provider": "telegram",
    "providerAccountId": "bot:personal",
    "eventType": "message",
    "text": "Hello from my provider"
  }'
```

| Method | Path | Purpose |
| --- | --- | --- |
| `GET`, `POST` | `/api/events` | List normalized local events or ingest an event that includes `adapterId`. |
| `POST` | `/api/adapters/{adapterId}/events` | Ingest an event for a known adapter. |
| `POST` | `/api/link/commands/poll` | A Link Package retrieves queued, approved Item commands for its context. |
| `POST` | `/api/link/commands/results` | A Link Package completes a queued command. |

An unknown provider account is quarantined. Ingestion alone never grants an
adapter permission to perform actions or access an account session.

## Compatibility endpoints

`/api/applications` is retired and returns a migration response. `/api/host-loads`
and the legacy singleton-Pocket lifecycle paths exist only for compatibility.
New clients should use Pockets, Items, and Loads.

## Where to look next

- [Entity Routing Kernel](entity-routing-kernel.md) explains account, grant,
  route, delivery, and replication semantics.
- [Computer Runtime Model](computer-runtime-model.md) explains monitoring,
  placement, and cross-Computer safety.
- [Pockets and Runtime Interfaces](pockets-runtime-interfaces.md) defines the
  Pocket composition contract.
- [Display Surfaces](display-surfaces.md) covers the display-specific grant and
  viewer protocol.
