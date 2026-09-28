# Entity Routing Kernel

Each `xalletd` host serves one entity, while authority belongs to the entity's
signed node graph. Provider events are routed
only after their `(adapterId, provider, providerAccountId)` tuple has been linked
to that entity. Unknown account events are retained in quarantine and never
execute routes implicitly.

Every host keeps a durable control-plane replica in `.xallet/control.db`. The adjacent
`.xallet/state.json` contains the local Ed25519 identity used for node pairing
and delivery signatures. Legacy node and control-event records are imported
into SQLite on startup; graphs containing more than one entity are rejected.

## Routing flow

1. An adapter submits a normalized event to `/api/events` or
   `/api/adapters/{adapterId}/events`.
2. Xallet resolves an adapter-independent active account link, derives its
   content and payload CIDs, and records the adapter observation.
3. Xallet matches active routes only when the content ID is new.
4. The route's grant filters the event through an explicit field allowlist.
5. Xallet creates a deterministic idempotent delivery in `pending_approval` or `queued`.
6. A trusted or paired entity node is selected by capability, placement, trust,
   freshness, and node ID.
7. The entity's selected coordinator signs the immutable envelope and sends it to the node's HTTP
   endpoint using at-least-once delivery semantics.

Remote endpoints require HTTPS. Device HTTP endpoints must use a loopback or
private IP address. Delivery requests include the entity, source node, delivery
ID, idempotency key, and a base64 Ed25519 signature over the request body.

## Runtime configuration

`xalletd` listens on `127.0.0.1:${PORT:-8090}` by default. Set `XALLET_BIND` to
an explicit address to expose it elsewhere. A non-loopback bind requires
`XALLET_ADMIN_TOKEN`; control-plane requests must then send that value as a
Bearer token.

Set `XALLET_ADVERTISE_URL` to the externally reachable base URL for a paired
host. Once an entity is configured, startup engine probing publishes both
`sync.control` and `runtime.workload.control` endpoints at that URL. Remote
node placements require HTTPS. `XALLET_ADVERTISE_HOST` separately controls the
host used for declared workload ports.

Configure `XALLET_TLS_CERT_FILE` and `XALLET_TLS_KEY_FILE` together to make
`xalletd` serve HTTPS. Entity ingress declarations are managed through
`POST /api/ingress` and reached at `/ingress/{ingressId}`. A declaration with
`tls: required` rejects plaintext requests. Ingress only selects trusted
workload endpoints with fresh running observations and distributes requests
across the healthy set.

The headless API and `xallet` CLI manage the entity, accounts, node endpoints,
grants, routes, quarantine, approvals, retries, deliveries, and audit history.
Independent clients may present those contracts visually. Configuration is
disabled rather than deleted so its audit history remains intact.

`GET /api/canonical-events` lists canonical content and
`GET /api/canonical-events/{contentId}` returns its retained adapter
observations and payload CIDs.

## Multiple hosts and provider bindings

Each Computer Node has one anchoring peer: `main` for a Host Node and `sync`
for a Guest Node. Extensions and mobile devices are Link peers attached to a
Node. One entity may nominate any Main peer as its
delivery coordinator. Other hosts retain the same routing configuration and
can host workloads or provider sessions without issuing duplicate deliveries.

An account link is the logical provider identity. Account bindings are the
node-local sessions for that identity. For example, one WhatsApp account can
have a desktop binding and a cloud binding, each with its own health, priority,
and capabilities. Session credentials remain local to each node.

Events retain adapter observation IDs, provider event aliases, binding IDs, and
payload CIDs. Xallet derives a versioned adapter-independent content ID from a
stable upstream key or conservative semantic identity document. Observations
with the same content ID create one deterministic delivery while every original
observation remains available for provenance and debugging. Outbound
capabilities prefer the highest-priority healthy account binding. See
`router-current-state-and-content-identity.md` for the identity boundary and
safety rules.

Host/sync peers register a `sync.control` endpoint. They exchange signed,
cursor-based replication batches with deterministic conflict resolution.
Account-scoped execution leases and the entity coordinator guard delivery;
receivers must still honor Xallet idempotency keys for at-least-once transport.
