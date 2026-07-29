# Client-Owned Nearby Transfers

Nearby discovery and file transfer are link-node capabilities. They run in
Xallet clients, not in `xalletd`.

## Responsibility boundary

Clients own:

- QR, local-network, Bluetooth, and platform-specific discovery;
- file selection, inbox selection, transfer streams, progress, cancellation,
  and notifications;
- temporary listeners and transport credentials;
- platform permissions, secure key storage, and background execution; and
- advertising `nearby.file.send` and `nearby.file.receive` when available.

`xalletd` owns:

- entity node membership, pairing, trust, and revocation;
- capability endpoints and account bindings;
- grants, approvals, routes, delivery metadata, and audit;
- signed requests to the selected link-node endpoint; and
- replication of control-plane records and transfer status metadata when
  durable coordination is required.

File contents and temporary nearby bootstrap secrets must not pass through or
be persisted by `xalletd`.

## Client contract

A client that provides nearby transfer registers a node capability endpoint
for `nearby.file.send` and/or `nearby.file.receive`. The endpoint is available
only while the client transport is active. Xallet may route an authorized
transfer intent to that endpoint, but the client negotiates and streams the
actual bytes directly.

The active Tauri desktop client implements the transport in Rust. The mobile
client implements the same host contract through Expo native modules backed by
Kotlin on Android and Swift/Network.framework on iOS. Wails no longer owns a
Nearby transport. Future clients should expose the same capability through
their platform link engines rather than adding a nearby server to the backend.
