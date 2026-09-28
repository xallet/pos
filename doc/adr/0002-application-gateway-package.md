# ADR 0002: Pocket application ingress is an Organizer Package

Status: accepted — initial persistent IPC implementation complete
Date: 2026-09-09

## Context

Xallet's backend is becoming declarative and composable. `xalletd` must retain
the authority that makes a route meaningful—Pocket planning, approval, durable
route leases, identity, audit, and public URL projection—without also owning
every native effect. Application ingress was one remaining runtime-owned
network effect: it bound listeners, allocated private upstream ports, and
proxied traffic to local application replicas.

That made a routed Pocket depend on in-process listener/proxy mechanics even
when its Container Manager and other environment behavior were selected as
independent Packages. It also made the Host Broker's ordinary short-lived
network permits insufficient: a gateway needs one listener decision while it
prepares a route and renewable exact upstream decisions while it forwards
connections over time.

## Decision

### Application ingress is `xallet.io/application-gateway`

The persistent Organizer Package owns native TCP listener and forwarding
mechanics through `xallet.gateway.v1`. Its descriptor provides
`gateway.application`, requires the Host Broker's `host.network.listen` and
`host.network.connect` capabilities, and is selected declaratively by
`RuntimeComposition`.

The standard development, desktop, guest, and server compositions include the
Package. An unconfigured development runtime may retain the old direct gateway
to make isolated development practical. Once a composition is explicit, an
absent Application Gateway Organizer makes a routed Pocket fail closed rather
than opening a listener in `xalletd`.

### The lifecycle has a route preparation boundary

1. The kernel projects an authorized Pocket plan into a bounded `prepare`
   request: service/endpoint identity, protocol, visibility, replica count,
   and requested or known ports. It never sends public hostnames, native
   container IDs, credentials, request bodies, or database access.
2. The kernel obtains exact Host Broker listener permits. The Organizer binds
   and holds its listeners, allocates private upstream ports where needed, and
   returns those concrete ports.
3. The kernel persists the returned ports, publishes durable route leases, and
   gives the selected Container Manager the private endpoints.
4. The kernel sends `activate` with fresh exact loopback upstream permits. The
   Organizer validates the permit matching each dial immediately before using
   it. Reconciliation re-activates running routes to renew these permits; an
   expired or mismatched permit denies that upstream connection.

This lets the Package be restarted and reconciled without importing kernel
implementation or retaining unauthorized native state.

### Broad binds remain exceptional and identity-bound

The Host protocol adds `NetworkScopeApplication`. It is valid only for a
listener and permits ephemeral port allocation only in that scope. The Host
Broker accepts an all-interface bind only when all of the following are true:

- the network intent is a listener with `scope: application`;
- the authorization carries `gateway.application.listen`; and
- the request is bound to a nonempty Pocket and gateway Item.

This is a narrow application-ingress exception, not a reusable way for any
Package to bind `0.0.0.0` or `::`. Ordinary broad listeners remain denied.

### Peer routing uses a separate Organizer boundary

The peer-route gateway signs and verifies Node-to-Node traffic with keys that
must remain in the kernel's platform key store. Its socket and forwarding
mechanics were subsequently extracted through the separate design in
[ADR 0004](0004-peer-route-organizer.md), using the one-time Package secret
delivery channel from [ADR 0003](0003-runtime-secret-delivery.md). It remains
deliberately separate from the Application Gateway Package.

## Consequences

- Application ingress is replaceable and independently built, with a typed
  persistent IPC boundary.
- The kernel maintains the security-sensitive route decision and durable
  record; the Organizer has only the native effect it needs.
- Gateway audit candidates contain route identities and transition kinds only;
  source addresses and private upstream targets remain Package-local, and the
  kernel selects and projects the durable audit entry.
- A selected package cannot reuse a first matching network permit for another
  upstream: permit validation searches for a decision that matches the full
  typed native intent.
- Composed deployments surface a missing ingress Package as unavailable rather
  than silently coupling application routing back into `xalletd`.

## Alternatives rejected

### Keep the proxy in `xalletd`

Rejected because it leaves a provider-adjacent native network effect bundled
into the kernel and prevents independent implementation, lifecycle, and
admission of application ingress.

### Permit generic all-interface listeners

Rejected because a generic exception would turn a route-specific operational
need into a broad ambient network privilege for unrelated Packages.

### Give peer-route behavior to the Application Gateway Package

Rejected because the peer gateway's signing key custody and replay admission
are materially different from local application forwarding. A Package must not
receive Node private-key material merely to own a socket.
