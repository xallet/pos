# Xallet Node Runtime Architecture

Xallet runs as one entity graph made of syncable nodes. Every node can combine
the `host`, `link`, and `sync` roles. The legacy singular `role` field remains
as the primary role for older clients; `roles` is canonical.

`xalletd` is the Xallet shell/runtime capability. A desktop app or remote
provider can run that shell as a `host + sync` node in the entity graph.

## Node Model

Placement describes where the node lives:

- **device:** a node running on a user's device, including desktop apps, browser
  extensions, and mobile apps.
- **remote:** a node running outside the user's device, including a sync
  provider, webhook worker, or server runtime.

Capabilities describe what the node can do:

- **Host role:** runs workloads and route execution for the entity. Expected
  capabilities include `core.runtime`, `workload.supervision`, `local.secrets`,
  `approval.authority`, `route.execution`.
- **Link role:** exposes browser, mobile, or provider context without acting as
  the durable runtime. Expected capabilities include `browser.context`,
  `browser.tabs`, `browser.scripting`, `browser.index`, `link.outbox`,
  `mobile.shareSheet`, `approval.prompt`.
- **Sync role:** stores, forwards, and retries delivery between nodes. Expected
  capabilities include `sync.storeForward`, `sync.presenceWatch`,
  `sync.deliveryRetry`.

Capabilities should stay primitive and grantable. Domain behavior built on top
of those primitives belongs in service metadata such as `features`, not in node
capabilities. For example, a policy-index service can advertise
`features=["policy.index", "site.policy-discovery"]` while relying on
`capabilities=["browser.history", "browser.index"]`.

Examples:

- macOS desktop app: `roles=[host,sync]`, `placement=device`, `platform=macos`,
  capabilities include `core.runtime` and `workload.supervision`.
- Chrome extension: `role=link`, `placement=device`, `platform=chrome`,
  capabilities include `browser.context` and `browser.index`.
- iOS app: `role=link`, `placement=device`, `platform=ios`, capabilities
  include `mobile.shareSheet` and `approval.prompt`.
- Cloud runtime: `roles=[host,sync]`, `placement=remote`, `platform=cloud`,
  capabilities include `route.execution` and `sync.storeForward`.
- Third-party sync provider: `roles=[sync]`, `placement=remote`,
  `platform=<provider>`, capabilities include `sync.storeForward`.

## Entity Node Graph

Every node belongs to an entity graph.

Minimum node record:

- `node_id`
- `entity_id`
- `roles`: any valid combination of `host`, `link`, and `sync`
- `placement`: `device` or `remote`
- `platform`: `macos`, `windows`, `linux`, `chrome`, `firefox`, `safari`,
  `ios`, a sync provider key, or another future platform key
- `capabilities`
- `public_key`
- `trust_level`
- `last_seen`
- `sync_cursor`

The product rule is:

```text
One entity, many syncable nodes.
Roles name the node's operating modes.
Capabilities define specific behavior.
Grants define authority.
Sync nodes can store and forward sealed data until target nodes are online.
```

## Sync Model

The durable sync model is append-only, signed, and cursor-based. Host/sync peers
exchange full control-plane mutations through registered `sync.control`
endpoints and apply deterministic last-writer conflict resolution. Link nodes
can still contribute browser/mobile events without storing the whole wallet.

The runtime API supports two directions:

- `GET /api/sync/events?after=<eventId>&limit=<n>` reads the local control log
  by cursor.
- `POST /api/sync/events` ingests a batch from a registered `paired` or
  `trusted` source node. The receiving node assigns local monotonic event IDs
  and preserves the remote trace as `sourceNodeId` and `sourceEventId`.
- `GET|POST /api/replication/events` exchanges signed entity, account,
  binding, grant, route, delivery, lease, and normalized-provider-event state.

## Discovery And Pairing

The runtime supports API-level discovery before network-level discovery:

- `GET /.well-known/xallet-node` and `GET /api/discovery` return the runtime's
  supported roles, placements, primitive capabilities, and endpoint paths.
- `GET /api/identity` returns the runtime's durable local node identity public
  key. The private key is stored only in local `.xallet/state.json`.
- `POST /api/pairing/tokens` creates a short-lived pairing token scoped to an
  entity and optional allowed roles.
- `POST /api/pairing/claim` lets another node submit the token with its node
  descriptor and an Ed25519 signature. A successful claim registers that node as
  `trustLevel=paired`.

Pairing claims sign this newline-delimited payload with the joining node's
private key:

```text
xallet-pairing-v1
<token>
<nodeId>
<entityId>
<role>
<placement>
<platform>
<publicKey>
[<comma-separated roles when the joining client uses the roles field>]
```

This supports local probing by browser extensions and configured remote probing
by sync providers. LAN discovery such as mDNS/Bonjour can later point clients at
the same discovery document.

Examples of syncable events:

- `NODE_REGISTERED`
- `NODE_SEEN`
- `ACCOUNT_LINKED`
- `GRANT_CREATED`
- `ROUTE_CREATED`
- `ROUTE_DISABLED`
- `EVENT_RECEIVED`
- `WORKLOAD_STARTED`
- `APPROVAL_REQUESTED`
- `APPROVAL_DECIDED`

A sync provider should provide reachability and durability, not automatic
ownership over local private resources. For third-party sync nodes, prefer
sealed envelopes: encrypted payloads with routing metadata and delivery state.

## Interface Responsibilities

### Desktop Application

The desktop app is a device `host` node with runtime capabilities. It should launch,
embed, or supervise local `xalletd`, then talk to it through the local gateway
API.

The current desktop console exposes the local node identity, creates scoped
pairing tokens, lists registered nodes, and shows the recent control-plane sync
log from the embedded gateway.

It owns the UX for:

- connected accounts and provider identities
- node registry and peer pairing
- grants, approvals, routes, and audit
- local workload health, logs, ports, and secrets
- sync status across device and remote nodes

### Browser Extensions

Browser extensions are device `link` nodes with browser capabilities. They
should work locally when no host node is online, queue safe link events, and
register or flush through a host or sync node when one becomes reachable.

The browser hub keeps a stable local Ed25519 node identity, discovers the
desktop host, submits signed pairing claims, and flushes queued browser-context
control events after pairing. Browser-use is a built-in hub capability because
tabs, page context, scripting, DOM extraction, and screenshots are inherent to a
browser link node. Its visible interface is an extension-action popup focused
on peer state and pairing, not a page-injected floating panel.

### iOS App

The iOS app is a device `link` node with mobile capabilities. It should provide
share-sheet actions, Safari extension surfaces, approval prompts, notification
interactions, camera/files access when granted, and device presence.

### Sync Providers

Sync providers are remote `sync` nodes with store-and-forward capabilities.
They can hold data for delivery to another node when that node is offline. They should
not need broad access to raw private data; encrypted envelopes are the preferred
shape for anything sensitive.
