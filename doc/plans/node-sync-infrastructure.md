# Node Sync Infrastructure Plan

This plan tracks the first backend infrastructure needed for Xallet's syncable
node graph.

## Target Shape

`xalletd` runs as a Main peer on a Host Node and as a Sync peer on a Guest
Node. Every Node belongs to an entity graph and Main/Sync peers exchange
append-only control-plane events. Browser extensions and the iOS app are Link
peers with browser/mobile capabilities, attached through a Host or Guest Node.

The first implementation should stay small:

1. Register Main, Sync, and Link peers through the local runtime API.
2. Record node lifecycle changes in an append-only control-plane event log.
3. Let another trusted node read those events using a cursor.
4. Let a trusted node post control-plane events back through the sync API.
5. Let another node discover the local runtime and pair through a short-lived
   token.
6. Keep storage simple until the profile/account persistence system is ready.

## Implemented Slices

### 1. In-Memory Node Sync Log

- Add `ControlEvent` models to Go and `@xallet/runtime-core`.
- Emit `NODE_REGISTERED` when a node first appears.
- Emit `NODE_SEEN` when a known node heartbeats or updates through the node API.
- Expose `GET /api/sync/events?after=<eventId>&limit=<n>` for cursor-based
  reads.
- Keep event IDs monotonic for a single running node so they can act as the
  first sync cursor.

### 2. JSON State Persistence

- Persist registered nodes, control events, and `syncSeq` to JSON.
- Use `XALLET_STATE_PATH` when set, otherwise `$XALLET_ROOT/.xallet/state.json`.
- Keep workload runtime status and adapter/channel event inbox in memory.
- Keep `.xallet/` ignored because it contains local runtime identity and sync
  traces.
- Continue using JSON until the durable profile/account storage system is ready.

### 3. Node/Peer Topology

- Treat `nodeKind` as `host` or `guest` for anchoring runtime peers.
- Treat `peerRole` as `main`, `sync`, or `link`.
- A Main peer anchors a Host Node; a Sync peer anchors a Guest Node; a Link
  peer attaches through `parentNodeId`.
- Use only `placement=device` and `placement=remote`.
- Model browser, mobile, runtime, and sync behavior as capabilities built on
  top of topology and placement.
- Reject the retired `role`, `roles`, and `allowedRoles` fields.
- Reject persisted state that predates the Node/Peer topology; Xallet must be
  reset and paired again rather than silently rewriting identity semantics.

### 4. Inbound Sync Ingestion

- Expose `POST /api/sync/events` for trusted node event batches.
- Require `sourceNodeId` to refer to a registered `paired` or `trusted` node.
- Preserve remote IDs as `sourceEventId` while assigning local monotonic
  `ctl_...` IDs for the local log.
- Deduplicate by `sourceNodeId + sourceEventId`.
- Update the source node's `syncCursor`, `lastSeen`, and `updatedAt` after
  ingestion.
- Persist ingested events and cursor updates to the JSON state file.

### 5. Discovery And Pairing Tokens

- Expose `GET /.well-known/xallet-node` and `GET /api/discovery` so local,
  extension, or configured remote clients can discover supported peer roles,
  placements, capabilities, and endpoint paths.
- Persist a durable local Ed25519 node identity in `.xallet/state.json`.
- Expose `GET /api/identity` for the local node ID and public key.
- Expose `POST /api/pairing/tokens` to mint short-lived pairing tokens scoped to
  an entity and optional allowed peer roles.
- Expose `POST /api/pairing/claim` so a node can claim a token with its node
  descriptor and Ed25519 signature, then be registered as `trustLevel=paired`.
- Keep pairing tokens ephemeral and in memory; the durable result is the paired
  node record plus the emitted control event.

### 6. Desktop Node Console

- Add Tauri commands for local node identity, registered nodes, pairing
  token creation, and recent sync control events.
- Add a desktop `Nodes` view that shows the durable local public identity,
  creates scoped pairing tokens, lists paired nodes with sync cursors, and
  displays the control-plane event log.
- Keep this as an operator console for the current local gateway; browser and
  remote sync clients still need their own pairing and delivery flows.

### 7. Browser Hub Link Node Pairing

- Add local link-node identity storage to the browser hub using an Ed25519 key
  pair persisted in extension storage.
- Add host discovery against `/.well-known/xallet-node`, signed pairing claims
  against `/api/pairing/claim`, and scoped browser link capabilities.
- Treat browser-use as a hub built-in because tabs, page context, scripting,
  DOM extraction, and screenshots are default capabilities of a browser link
  node, not a separate node.
- Replace the page-injected floating hub UI with an extension-action popup that
  lists peers, local link-node status, and compact pairing controls.
- Add a small hub-owned link outbox that records active-tab browser context
  events and flushes them to `/api/sync/events` once the desktop host is paired
  and online.
- Add browser extension origins to backend CORS so extension UIs and background
  workers can call the local gateway consistently.

## Later Slices

- Add pairing approval UX and public-key challenge/response hardening.
- Add signed sync envelopes so remote nodes cannot forge device-local events.
- Add conflict policy per object type, starting with node records, grants, and
  routes.
- Add active reachability checks, LAN discovery, and sync-provider delivery
  status to the desktop node view.
