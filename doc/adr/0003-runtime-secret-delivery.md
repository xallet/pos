# ADR 0003: Persistent Package secrets use one-time local delivery

Status: accepted — initial OCI Manager implementation complete
Date: 2026-09-10

## Context

Xallet Package requests, results, audit records, and Computer graph
projections must never contain raw secret values. That rule is straightforward
for a one-shot Package process: the host can provide a value in that process's
startup environment for a single invocation.

It is unsafe and impractical for a persistent IPC Package. Changing the child
process environment per request would require restarting it, and putting the
value in `xallet.plugin.v1` would make it available to normal request handling,
logs, traces, and accidental result forwarding. The OCI Manager needs
per-Container environment values and registry passwords, so it exposed this
gap first. The subsequent peer-route extraction also needed to hand a route
credential to a selected Package without exposing Node signing keys or
serializing the credential through a normal Package message.

## Decision

### Opt in declaratively

A persistent Package may receive one-time runtime values only when both its
registry manifest and handshake descriptor declare this exact static reference:

```yaml
secretRefs:
  - name: XALLET_RUNTIME_SECRET_DELIVERY
    capability: secret.runtime.delivery
```

This reference grants access to the delivery mechanism, not broad access to
the host's secret store. It does not identify a user secret or create an
approval, grant, Node membership, or peer authority.

### Use a separate, local protocol

`xallet.secret-delivery.v1` is a dedicated local transport, separate from
`xallet.plugin.v1`.

1. When an opted-in Package process starts, `xalletd` gives it a private IPC
   endpoint and a random per-process session in startup-only environment
   variables.
2. The kernel binds each transient value to the selected Package ID and
   returns an opaque `{ environmentKey, handle }` reference to the typed
   Package-specific request. The reference has no secret value.
3. Immediately before its native effect, the Package resolves that one handle
   over the private endpoint using its Package ID and startup session.
4. The host checks the Package/session/handle binding, expires handles after
   one minute, consumes the handle before returning the value, and never
   persists, lists, or exposes the delivery state publicly.

The local endpoint uses the existing private IPC transport: Unix sockets with
`0600` permissions on supported Unix hosts and the restricted current-user
named-pipe transport on Windows. Packages use the public
`github.com/xallet/xallet/sdk/secretdelivery` client; they do not import runtime code.

### OCI Manager is the first consumer

`xallet.oci.v1` carries only opaque `secretDeliveries`. Each delivery key must
already be declared by the request's `secretEnvironmentKeys` or registry
password key. The OCI Manager additionally verifies that the normal Plugin
request carries the static delivery reference. It resolves the opaque handle
only to populate the native OCI command environment or login stdin; it never
copies the value into a Plugin result, normal payload, log, or response.

Persistent Packages reject `PluginInvocation.SecretEnvironment`. That
one-shot compatibility field remains limited to one-shot stdio Packages.

## Consequences

- Dynamic values can reach selected persistent Packages without weakening the
  normal Package protocol's no-secret boundary.
- A leaked or replayed handle is short lived and single use; a replaced Package
  process receives a new session and invalidates that Package's outstanding
  handles.
- The kernel retains the only authority to issue a delivery. A Package cannot
  enumerate, name, or retrieve arbitrary host secrets.
- The peer-route Organizer now uses this mechanism for its generated local
  credential. Its separate digest-only signing facade is defined by
  [ADR 0004](0004-peer-route-organizer.md); Node private keys and replay/trust
  admission remain kernel-owned.

## Alternatives rejected

### Put dynamic values in `xallet.plugin.v1`

Rejected because normal plugin request/result envelopes are deliberately
observable implementation boundaries. A secret there could leak through
logging, tracing, audits, diagnostics, or a future Package implementation.

### Restart a persistent Package with a changed environment

Rejected because it destroys long-running Package lifecycle state, introduces
races between operations, and turns a scoped operation value into broad
process-lifetime configuration.

### Give Packages a generic secret-manager API

Rejected because it would allow a selected Package to discover or retrieve
unrelated host secrets. Delivery is intentionally push-only, exact,
short-lived, and initiated by a kernel-approved operation.
