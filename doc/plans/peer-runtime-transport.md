# Peer Runtime Transport

## Purpose

This is the package that lets an Entity use several Computers as one deliberate
operating environment without giving one Computer access to another
Computer's Docker, Podman, Apple Container, files, or browser profile.

It serves three concrete flows:

1. A Pocket on one Computer calls an entity-visible service on another through
   its stable `.xt` name.
2. A stopped `transferable-local` XSI volume moves by explicit snapshot handoff
   through an approved Link peer, then is explicitly imported and restored on
   the target Computer.
3. A user discovers and pairs a nearby Computer or Link peer without exposing
   a private key or treating LAN presence as trust.

## Boundary

`xalletd` owns entity membership, route policy, placement, handoff intent,
receipts, audit, and safe status. A Computer owns its OCI runtimes. Link peers
own local-network discovery, platform permission, Nearby streams, private
inboxes, and secure-key storage.

Neither the peer gateway nor a storage handoff grants engine control. A
service request crosses a named Xallet route; a source archive crosses a
client-owned Nearby stream. Native runtime IDs, host paths, browser data,
file names, file bytes, temporary transport secrets, and OCI sockets do not
replicate through the Entity control plane.

## XNI peer gateway

The first peer-network driver is an application gateway, not a generic
overlay:

```text
Pocket Item -> local Xallet gateway -> signed HTTPS peer gateway
            -> target local gateway -> selected local Load
```

- A route lease remains the durable identity and policy record.
- A target Main peer publishes a dedicated HTTPS `xni.peer.gateway` endpoint.
  Even when general device-local endpoints may use private HTTP, XNI peer
  routes require HTTPS because they can carry provider/account request bodies.
  Requests bind the route lease,
  source Main peer, method, path, expiry, and body digest in a node signature.
- The target checks entity membership, trust, lease freshness, visibility, and
  both exact source and target ownership before proxying only to the lease's
  local gateway port. A different trusted Main peer cannot reuse the lease.
- Each accepted peer signature creates a short-lived, local durable receipt.
  Replaying the same signed request is rejected, including after a daemon
  restart. The receipt stores only a signature hash, source, lease, and expiry.
- Accepted requests are audited by source/target Computer, Pocket route, and
  method only—never by path, query, headers, or body.
- Route leases replicate the declared `.xt` hostname separately from a
  Computer address and listener port. That makes the name a portable route
  identity, not an implicit Docker/Podman network or arbitrary peer address.
- HTTP and WebSocket are the initial protocols. Raw TCP/UDP, service mesh
  semantics, and a WireGuard-style overlay are separate drivers that need
  their own firewall, lifecycle, and audit design.

Entity DNS is therefore local resolver state backed by replicated route leases.
Wildcard public DNS and ACME certificate issuance are separately selected
Organizer Packages, not assumptions in Pocket YAML or provider code in
`xalletd`. See `doc/ingress-provider-boundary.md` for the contract.

## XSI transfer lifecycle

```text
snapshot -> requested -> received -> imported -> restored -> placement move
```

- `requested` is a source Main peer's signed authorization for one trusted
  target Computer and one approved receiver Link peer.
- `received` is a receiver Link peer's signature that it verified the handoff
  and put the exact archive in its private inbox. It is not import or restore.
- `imported` will be a target Main peer's signature after an explicit import
  provider verifies the snapshot digest and stores an opaque local artifact.
- `restored` will require an empty stopped `transferable-local` destination.
- Only after `restored` can a new placement use that target's new local XSI
  anchor. The operator completes that transition with
  `POST /api/loads/{loadId}/placement/move`, naming the target Computer,
  target volume UUID, and handoff UUID. Xallet checks the stopped source,
  logical volume manifest, expiry, and signed restored attestation before
  writing a new placement revision. There is never an automatic replacement
  volume or live migration.

The backend records signed `received`, `imported`, and `restored` state
transitions. A Link client implements the concrete source offer and target
receive/stage/import path through Nearby, while target xalletd signs and
submits the latter two attestations after its own digest verification.
An explicit placement move remains a separate XSI operation; transfer
completion must never start or relocate a Pocket by itself. Starting the
relocated Load is a separate approval-aware placement dispatch.

## Discovery and key providers

Discovery is an opt-in Link peer capability. The desktop Nearby provider
advertises an active transfer session as `_xallet-nearby._tcp.local.` with
only public node metadata, a short session code, capability names, and a
discovery endpoint. The bootstrap secret stays in the QR/manual URL fragment,
never in mDNS. Discovery creates a local candidate, never trust; pairing still
requires the normal signed claim and user approval. QR/manual bootstrap
remains supported and is required across network boundaries.

Private signing keys are behind a key-provider interface. xalletd on macOS
uses a generic-password record in the login Keychain. Windows uses DPAPI in
`CurrentUser` scope and persists only its encrypted blob. In both cases,
runtime state contains only `keyProvider`, `keyReference`, and the public key;
plaintext key bytes are loaded into daemon memory only for signing and never
appear in subprocess arguments or the runtime snapshot. The permission-scoped
`file-development` provider remains explicit for standalone/test stores and
as the visible Linux default until a universal non-interactive Secret
Service/TPM contract is available. Mobile secure enclaves remain a client-side
platform implementation.

An unavailable or invalid protected key does not prevent the daemon from
starting or refreshing the privacy-safe local Computer graph. Public peer
identity remains readable, while every operation that requires a peer
signature fails closed until the protected key is restored. This preserves
monitoring without silently rotating an owned Entity's peer identity.

Isolated development and acceptance runs may set
`XALLET_NODE_KEY_PROVIDER=file-development`; this keeps the temporary node key
under the configured state directory and must not replace the platform
provider for a normal desktop identity.

## Current implementation

- The initial inbound peer gateway is implemented at
  `POST|GET|... /rpc/xallet.peer.v1/route-leases/{routeLeaseId}/{path}`. It supports signed
  HTTP requests (including WebSocket handshakes) for active entity-visible
  leases and deliberately rejects `CONNECT` and arbitrary ports.
- `xni.peer.gateway` is advertised alongside the remote-load and sync
  endpoints only when the Computer has an HTTPS control advertise URL. A
  development HTTP control URL retains the record as disabled, so placement
  can explain why a cross-Computer route cannot bind.
- A target Computer submits its signed snapshot import/restore attestation to
  the source through `volume-snapshot-handoff.attest` on the source's pinned
  `runtime.node.control.rpc` endpoint. The legacy
  `xsi.snapshot.handoff.control` collection remains only as a development
  fallback when the source has not published Node-control RPC; neither route
  is a file-upload endpoint.
- The source Computer realizes active distributed route leases as a local
  credential-protected HTTP/WS proxy. It resolves the target peer gateway from
  the replicated lease, then injects a short-lived signed peer-gateway request
  only after the local Container reaches the proxy.
- Route leases now retain `hostname` (for example `api.pocket.xt`) and the
  route collection accepts `?hostname=`. The hostname is resolved for a
  consuming Container by its runtime-only `/etc/hosts` mapping to the local
  peer proxy; it is not a machine-wide or public DNS record.
- `placement.strategy: distributed` materializes each container Item as a
  portable Load. When both sides of an Item `connects` relationship have
  explicit placements and the provider reports a fresh ready observation for
  its exact placement revision, the consumer Computer publishes/renews a lease
  to the provider's entity-visible published HTTP/WS endpoint. It releases the
  lease when that placement disappears, becomes stale, stops, or is unhealthy,
  and when its local source consumer is stopped. This establishes real peer
  route lifecycle without letting YAML select a live Computer. Replicated
  provider observations and lease changes wake
  affected Pocket reconciliation immediately rather than waiting for its
  periodic pass.
- A source Computer now realizes each active lease as a local HTTP/WS proxy.
  The proxy requires a random route credential, removes it before forwarding,
  and signs the request through `xni.peer.gateway`. The credential and local
  port are injected only into the consuming Container's runtime environment
  and `/etc/hosts` mapping; they are not persisted in a Pocket, lease, audit
  record, or replication event. A missing lease or peer-gateway advertisement
  leaves the desired-running consumer Load `blocked` until the route exists.

## Delivery status

Completed:

1. Signed Nearby receiver receipt and target import/restore attestation.
2. Fixed-path target snapshot staging/import with independent digest checks.
3. Local `.xt` host mapping to a credential-gated, signed remote peer proxy.
4. Opt-in Nearby mDNS discovery and macOS Keychain-backed node keys.

Future drivers remain deliberately separate: public DNS/ACME, generic L4 or
overlay networking, cross-platform secure-key providers, and active storage
replication. They must not be inferred from the HTTP/WS peer gateway or the
explicit snapshot handoff workflow.
