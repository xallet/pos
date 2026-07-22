# Entity Routing Kernel

Each `xalletd` host is authoritative for one entity. Provider events are routed
only after their `(adapterId, provider, providerAccountId)` tuple has been linked
to that entity. Unknown account events are retained in quarantine and never
execute routes implicitly.

The durable control plane is stored in `.xallet/control.db`. The adjacent
`.xallet/state.json` contains the local Ed25519 identity used for node pairing
and delivery signatures. Legacy node and control-event records are imported
into SQLite on startup; graphs containing more than one entity are rejected.

## Routing flow

1. An adapter submits a normalized event to `/api/events` or
   `/api/adapters/{adapterId}/events`.
2. Xallet resolves an active account link and matches active routes.
3. The route's grant filters the event through an explicit field allowlist.
4. Xallet creates an idempotent delivery in `pending_approval` or `queued`.
5. A trusted or paired entity node is selected by capability, placement, trust,
   freshness, and node ID.
6. The authority signs the immutable envelope and sends it to the node's HTTP
   endpoint using at-least-once delivery semantics.

Remote endpoints require HTTPS. Device HTTP endpoints must use a loopback or
private IP address. Delivery requests include the entity, source node, delivery
ID, idempotency key, and a base64 Ed25519 signature over the request body.

## Runtime configuration

`xalletd` listens on `127.0.0.1:${PORT:-8090}` by default. Set `XALLET_BIND` to
an explicit address to expose it elsewhere. A non-loopback bind requires
`XALLET_ADMIN_TOKEN`; control-plane requests must then send that value as a
Bearer token.

The desktop application's **Router** view manages the entity, accounts, node
endpoints, grants, routes, quarantine, approvals, retries, deliveries, and
audit history. Configuration is disabled rather than deleted so its audit
history remains intact.
