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

When an active client Nearby session can use multicast DNS, it publishes an
opt-in `_xallet-nearby._tcp.local.` record. The record contains only the
protocol schema, public advertiser node ID, short session code, supported
Nearby file capabilities, and a discovery endpoint without a fragment. The
session secret remains exclusively in the QR/manual URL fragment and is never
placed in DNS, a backend record, logs, or an audit event.

Discovery creates a local candidate only; it never joins a session, grants
trust, or approves a peer. Candidates are removed on a withdrawal event or
after 90 seconds without a refreshed observation. QR/manual URLs remain the
normal cross-network bootstrap and the fallback when multicast is unavailable.
The advertising client does not publish its loopback fallback and ignores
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

The mobile reference client implements the contract through Expo native modules
backed by Kotlin on Android and Swift/Network.framework on iOS. Other clients
should expose the same capability through their platform Link engines rather
than adding a nearby server to the backend. No official desktop transport is
shipped.

After the target daemon has a verified imported snapshot (and, later, a
verified restore), `POST /api/volumes/{targetVolumeId}/snapshots/{snapshotId}/handoff-attestations`
lets it verify the source handoff signature, sign with the target Computer
identity, and submit the attestation to the source's advertised XSI endpoint.
The Link need not hold a Computer private key or make an arbitrary
cross-Computer request; source endpoint discovery, Computer signing, and remote
delivery remain in the daemon's verified XSI handoff flow.
