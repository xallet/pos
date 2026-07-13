# Node Sync Infrastructure Plan

This plan tracks the first backend infrastructure needed for Xallet's syncable
node graph.

## Target Shape

`xalletd` should run as the same shell capability on device and remote `host`
nodes.
Every node belongs to an entity graph and can exchange append-only
control-plane events with trusted nodes. Browser extensions and the iOS app are
device `link` nodes with browser/mobile capabilities. Third-party sync
providers are remote `sync` nodes with store-and-forward capabilities.

The first implementation should stay small:

1. Register host, link, and sync nodes through the local runtime API.
2. Record node lifecycle changes in an append-only control-plane event log.
3. Let another trusted node read those events using a cursor.
4. Keep the storage in memory until the profile/account persistence layer is
   ready.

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
- Continue using JSON until the durable profile/account storage layer is ready.

### 3. Device/Remote Placement Normalization

- Treat `role` as one of `host`, `link`, or `sync`.
- Use only `placement=device` and `placement=remote`.
- Model browser, mobile, runtime, and sync behavior as capabilities layered on
  top of role and placement.
- Reject new `role=peer` writes.
- Normalize legacy persisted `role=peer` to `host`, `link`, or `sync` from
  capabilities.
- Normalize legacy persisted `placement=browser` and `placement=mobile` to
  `device`.

## Later Slices

- Add node-to-node pairing with public keys and trust levels.
- Add signed sync envelopes so remote nodes cannot forge device-local events.
- Add inbound sync ingestion for trusted nodes.
- Add conflict policy per object type, starting with node records, grants, and
  routes.
- Surface node presence and sync cursors in the desktop app.
