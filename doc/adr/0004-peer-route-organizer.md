# ADR 0004: Local peer-route forwarding is an Organizer Package

Status: accepted — persistent IPC implementation complete
Date: 2026-09-25

## Context

An active distributed Pocket route needs a local `.xt` listener on its source
Computer and an HTTPS hop to the trusted target Main peer. The original
implementation performed both native effects inside `xalletd`: it generated a
local Basic credential, opened an all-interface listener, buffered the request
body, signed the request with the local Node key, and sent the remote request.

The listener and forwarding are replaceable Computer behavior and therefore
belong in an Organizer Package. Route leases, Entity membership, peer trust,
replay admission, endpoint selection, and Node key custody are kernel
authority and must not move into that Package. Request bodies and generated
route credentials must also remain outside ordinary Plugin messages.

ADR 0003 established the one-time local delivery mechanism needed to hand the
generated route credential to a persistent Package without weakening the
normal Package protocol.

## Decision

### Select a dedicated Organizer

`xallet.io/peer-route-gateway` provides `gateway.peer-route` and implements the
typed `xallet.peer-route.v1` contract over persistent local Package IPC. It
owns:

- the local `0.0.0.0:0` listener;
- constant-time verification of the generated per-route Basic credential;
- bounded request-body buffering and SHA-256 hashing;
- removal of caller-supplied authorization and Xallet signing headers; and
- the permitted outbound HTTPS request and response forwarding.

The bind intent carries route identity, hostname, protocol, and one opaque
`secretDelivery` handle. It never carries the credential value, remote peer
URL, request body, or signing key. Bind responses contain only the allocated
listener port and safe lifecycle state.

An explicit `RuntimeComposition` must select this Organizer before a
distributed peer route can start. The former direct implementation remains
only as an unconfigured development and isolated-test fallback.

### Keep signing behind a private facade

The Package receives a random per-process session and private local endpoint
at startup. For each authenticated local request it calls
`xallet.peer-route-facade.v1` with only:

- its Package identity and startup session;
- the active route lease ID;
- HTTP method and relative request URI; and
- the SHA-256 request-body digest.

The kernel verifies that the session and route were bound by the admitted
Package invocation, revalidates the active lease, Entity and trusted Main peer,
resolves the peer's enabled HTTPS gateway, and signs the final URI and digest
with the locally protected Node key. The response contains the resolved HTTPS
target, public signing headers, and one exact Host Broker connect decision.
Private key bytes and request bodies never cross the facade.

The Package validates the returned `host.network.connect` permit immediately
before its HTTP transport performs the request. It calls the transport's
single `RoundTrip` operation, so redirects cannot silently change the permitted
destination, and the production transport does not inherit an ambient HTTP
proxy.

### Give peer listeners their own Host scope

The Host protocol defines `NetworkScopePeerRoute`. An ephemeral all-interface
listener is allowed only when the request:

- uses `scope: peer-route` and `host.network.listen`;
- carries `gateway.peer-route.listen`; and
- is bound to nonempty Pocket and Item identities.

This policy is distinct from `NetworkScopeApplication`; neither gateway may
reuse the other's listener authorization.

### Keep the route URL sensitive

The kernel generates the local Basic credential and delivers it to the
Organizer through `xallet.secret-delivery.v1`. The resulting credentialed
local URL is retained only in ephemeral Pocket-controller memory and merged
into the Container's `SensitiveEnvironment`, not its ordinary environment.
The selected OCI Manager therefore receives it through its own one-time secret
delivery path immediately before Container creation.

## Consequences

- Explicit compositions no longer open peer-route listeners or send peer HTTPS
  requests from `xalletd`.
- A compromised peer-route Package can use only its admitted active leases and
  exact short-lived native permits; it cannot obtain a Node private key or use
  the facade as a general signer or HTTP client.
- Stopping or pruning a lease closes the Package listener, including tracked
  hijacked connections, and removes the corresponding facade binding.
- Unix uses the existing private socket transport and Windows uses its
  restricted current-user named-pipe equivalent.
- Unix installations whose data-root path exceeds the portable socket-path
  budget use a deterministic per-instance directory under `/tmp`; that
  directory is still required to be mode `0700` and must not be a symlink.

## Alternatives rejected

### Give the Organizer the Node private key

Rejected because forwarding mechanics do not justify peer identity custody.
It would also make Package replacement and compromise materially more
dangerous.

### Send the request body through the facade

Rejected because provider and account payloads do not belong in kernel IPC,
audit, logging, or signing-service request handling. A digest is sufficient to
bind the signature to the exact body.

### Reuse the application-gateway Package or listener scope

Rejected because local Pocket ingress and authenticated Node-to-Node routing
have different authority, credentials, destinations, and lifecycle. Their
native permissions remain independently selectable and auditable.
