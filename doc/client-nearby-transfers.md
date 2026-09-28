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

## LAN discovery

When an active desktop Nearby session can use multicast DNS, it publishes an
opt-in `_xallet-nearby._tcp.local.` record. The record contains only the
protocol schema, public advertiser node ID, short session code, supported
Nearby file capabilities, and a discovery endpoint without a fragment. The
session secret remains exclusively in the QR/manual URL fragment and is never
placed in DNS, a backend record, logs, or an audit event.

Discovery creates a local candidate only; it never joins a session, grants
trust, or approves a peer. Candidates are removed on a withdrawal event or
after 90 seconds without a refreshed observation. QR/manual URLs remain the
normal cross-network bootstrap and the fallback when multicast is unavailable.
The desktop client does not advertise its loopback fallback and ignores
loopback-only discovery records, since they cannot be reached by another
Computer.

## Client contract

A client that provides nearby transfer registers a node capability endpoint
for `nearby.file.send` and/or `nearby.file.receive`. The endpoint is available
only while the client transport is active. Xallet may route an authorized
transfer intent to that endpoint, but the client negotiates and streams the
actual bytes directly.

For an XSI snapshot handoff, the receiver verifies the source-host handoff
signature and its snapshot digest before accepting the archive. Once the bytes
are in the receiver's private inbox, it signs a receipt with its paired Link
peer key and posts that receipt to the source host's narrow handoff callback.
The receipt advances the handoff to `received`; it must not claim that the
target Computer imported or restored the data. Import, empty-destination
restore, and any resulting placement move remain separate explicit operations.
When the selected target Computer's local storage provider completes either
step, it signs the corresponding `imported` or `restored` handoff attestation.
The source control plane verifies that target identity and sequence, while the
provider retains its private inbox and artifact reference.

The active Tauri desktop client implements the transport in Rust. The mobile
client implements the same host contract through Expo native modules backed by
Kotlin on Android and Swift/Network.framework on iOS. Future clients should
expose the same capability through their platform link engines rather than
adding a nearby server to the backend.

The desktop Link also exposes `offer_nearby_volume_snapshot(snapshotId)` for
an already-open Nearby session. It accepts only a UUID snapshot ID and resolves
only the regular archive at its own Xallet runtime root’s
`.xallet/storage/snapshots/{snapshotId}.tar.gz` location. This gives the Link
the source bytes without a daemon download endpoint, a raw archive path in the
control-plane API, or a UI dependency. The normal signed receiver receipt and
target import/restore attestation still determine the handoff state.

On the receiving Computer, `import_nearby_volume_snapshot` accepts the known
target-volume UUID, source snapshot UUID, received Nearby file ID, expected
size, and expected SHA-256. The Link hashes the received bytes, stages them
atomically at its own fixed snapshot location only on an exact match, and asks
the local daemon to import metadata. The daemon re-hashes that staged archive
before it records the local snapshot. It exposes neither a file-upload route
nor a client-provided filesystem path.

After the target daemon has a verified imported snapshot (and, later, a
verified restore), `POST /api/volumes/{targetVolumeId}/snapshots/{snapshotId}/handoff-attestations`
lets it verify the source handoff signature, sign with the target Computer
identity, and submit the attestation through the source's pinned Node-control
RPC endpoint. A legacy advertised XSI endpoint is used only during development
when the source has not published Node-control RPC. The Desktop Link need not
hold a Computer private key or make an arbitrary cross-Computer request.

The desktop command is
`submit_nearby_volume_snapshot_handoff_attestation`. It takes source control
metadata plus either `imported` or `restored`, invokes only the local daemon,
and leaves source endpoint discovery, Computer signing, and remote delivery to
the daemon's verified snapshot-handoff flow.
