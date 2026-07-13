# Xallet Node Runtime Architecture

Xallet should run as one entity graph made of syncable nodes. Every node can
participate in the graph, but `role` names its operating mode: `host`, `link`,
or `sync`.

`xalletd` is the Xallet shell/runtime capability. A desktop app or remote
provider can run that shell as a `host` role node in the entity graph.

## Node Model

Placement describes where the node lives:

- **device:** a node running on a user's device, including desktop apps, browser
  extensions, and mobile apps.
- **remote:** a node running outside the user's device, including a sync
  provider, webhook worker, or server runtime.

Capabilities describe what the node can do:

- **Host role:** owns or runs runtime authority for the entity. Expected
  capabilities include `xallet.runtime`, `workload.supervision`, `local.secrets`,
  `approval.authority`, `route.execution`.
- **Link role:** exposes browser, mobile, or provider context without acting as
  the durable runtime. Expected capabilities include `browser.context`,
  `browser.tabs`, `browser.scripting`, `policy.index`, `link.outbox`,
  `mobile.shareSheet`, `approval.prompt`.
- **Sync role:** stores, forwards, and retries delivery between nodes. Expected
  capabilities include `sync.storeForward`, `sync.presenceWatch`,
  `sync.deliveryRetry`.

Examples:

- macOS desktop app: `role=host`, `placement=device`, `platform=macos`,
  capabilities include `xallet.runtime` and `workload.supervision`.
- Chrome extension: `role=link`, `placement=device`, `platform=chrome`,
  capabilities include `browser.context` and `policy.index`.
- iOS app: `role=link`, `placement=device`, `platform=ios`, capabilities
  include `mobile.shareSheet` and `approval.prompt`.
- Third-party sync provider: `role=sync`, `placement=remote`,
  `platform=<provider>`, capabilities include `sync.storeForward`.

## Entity Node Graph

Every node belongs to an entity graph.

Minimum node record:

- `node_id`
- `entity_id`
- `node_role`: `host`, `link`, or `sync`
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
Role names the node's operating mode.
Capabilities define specific behavior.
Grants define authority.
Sync nodes can store and forward sealed data until target nodes are online.
```

## Sync Model

The first sync model should be append-only and cursor-based. Nodes record local
control-plane events and exchange them with trusted host or sync nodes. Link
nodes can contribute browser/mobile events without owning the whole wallet
control plane.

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

### iOS App

The iOS app is a device `link` node with mobile capabilities. It should provide
share-sheet actions, Safari extension surfaces, approval prompts, notification
interactions, camera/files access when granted, and device presence.

### Sync Providers

Sync providers are remote `sync` nodes with store-and-forward capabilities.
They can hold data for delivery to another node when that node is offline. They should
not need broad access to raw private data; encrypted envelopes are the preferred
shape for anything sensitive.
