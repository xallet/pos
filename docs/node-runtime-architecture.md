# Xallet Node Runtime Architecture

Xallet should run as one backend shell with different placements and node roles.

`xalletd` is the Xallet shell: the backend node runtime that owns registry
loading, account/control-plane APIs, route execution, workload supervision,
events, grants, audit, and sync.

## Node Roles

### Host Nodes

Host nodes run the Xallet shell directly. They are allowed to own durable
control-plane state for an entity.

Current host placements:

- **Device host:** macOS, Windows, and Linux desktop applications. The desktop
  app embeds or supervises local `xalletd` and provides the user interface for
  talking to it.
- **Remote host:** cloud or server `xalletd`. The remote node handles durable
  webhooks, public APIs, background routes, and sync relay when device hosts are
  offline.

Device hosts are preferred for private account sessions, files, browser/device
context, local models, and local workloads. Remote hosts are preferred for
always-on integrations and routes that do not require private local state.

### Peer Nodes

Peer nodes connect to a host node and expose constrained capabilities. They do
not become the main authority for grants, account state, or route policy.

Current peer placements:

- Chrome/Chromium extension
- Firefox extension
- Safari extension
- iOS app

Peers can provide browser context, page access, mobile/share-sheet actions,
approval prompts, device presence, lightweight local cache, and capability
events. They should send events and capability updates to a host, then receive
approved commands back from the host.

## Entity Node Graph

Every node belongs to an entity graph.

Minimum node record:

- `node_id`
- `entity_id`
- `node_role`: `host` or `peer`
- `placement`: `device`, `remote`, `browser`, or `mobile`
- `platform`: `macos`, `windows`, `linux`, `chrome`, `firefox`, `safari`,
  `ios`, or another future platform key
- `capabilities`
- `public_key`
- `trust_level`
- `last_seen`
- `sync_cursor`

The product rule is:

```text
One entity, many nodes.
Host nodes make durable decisions.
Peer nodes provide constrained capabilities.
All nodes sync through the entity graph.
```

## Sync Model

The first sync model should be append-only and cursor-based. Each host records
local control-plane events and exchanges them with other trusted host nodes.
Peer nodes can contribute events through a host, but should not own the durable
entity log by default.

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

The remote host should provide reachability and durability, not automatic
ownership over local private resources. A device host can keep local-only
records local unless a route, grant, or explicit sync policy allows movement.

## Interface Responsibilities

### Desktop Application

The desktop app is the device host interface. It should launch, embed, or
supervise local `xalletd`, then talk to it through the local gateway API.

It owns the UX for:

- connected accounts and provider identities
- node registry and peer pairing
- grants, approvals, routes, and audit
- local workload health, logs, ports, and secrets
- sync status across device and remote hosts

### Remote Runtime

Remote `xalletd` runs the same shell in a cloud/server placement. It should
support:

- durable webhook receivers
- public route endpoints
- background route execution
- entity sync relay
- remote-host workload execution

It must respect the same grants, route policies, and placement rules as the
device host.

### Browser Extensions

Browser extensions are peer nodes. They should expose browser-native
capabilities and send browser events to a host node. The extension can have a
local cache and standalone UI, but durable policy decisions belong to host
nodes.

### iOS App

The iOS app is also a peer node for now. It should provide mobile-native
capabilities such as share-sheet actions, Safari extension surfaces, approval
prompts, notification interactions, camera/files access when granted, and
device presence. It should not be treated as a durable host until there is a
specific reason to accept iOS runtime and background limits.

