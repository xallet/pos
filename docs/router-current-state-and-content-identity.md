# Xallet Router: Current State and Content-Identity Boundary

## Implemented baseline

Xallet currently gives one entity a signed graph of trusted nodes. Desktop and
cloud runtimes can both be `host` and `sync` nodes; browser extensions and
mobile applications join as device/link nodes and advertise narrower
capabilities.

The control plane persists entities, logical provider accounts, node-local
account bindings, grants, routes, approvals, deliveries, quarantine, audit,
execution leases, and replication cursors in SQLite. Host/sync peers exchange
signed mutation batches. One nominated host coordinates delivery execution,
while an account-scoped execution lease and delivery idempotency key guard
against duplicate actions.

Provider events are normalized, resolved to an active account, filtered through
an explicit grant allowlist, matched to capability-addressed routes, and
delivered to an eligible node. Unknown accounts are quarantined. Deliveries are
durable, signed, approval-aware, retryable, and auditable.

The first distributed-host implementation deduplicates observations carrying
the same provider event ID. That works when every binding exposes the same
upstream ID, but it is not a sufficient identity boundary for heterogeneous
adapters.

## Why the next boundary is necessary

The same WhatsApp account may be connected through a desktop library and a
cloud webhook provider. Those adapters can:

- use different adapter and event IDs;
- wrap or omit different payload fields;
- observe the event at different times;
- encode the same attachment or sender differently.

Raw payload equality and adapter event-ID equality therefore cannot determine
whether two observations represent the same logical event. Conversely, hashing
only message text would incorrectly merge legitimate repeated messages.

Xallet needs three distinct identities:

1. **Observation ID** — one adapter/session observation.
2. **Payload CID** — the canonical bytes of that observation's normalized
   provider payload.
3. **Content ID** — the adapter-independent logical event used for routing and
   delivery idempotency.

## Content-identity design

Xallet uses a CIDv1-compatible identifier: a base32 multibase encoding of a
version, codec, and SHA-256 multihash. `raw` codec identifies observation
payloads; `dag-json` identifies semantic event identity documents. This borrows
IPFS content-addressing without requiring Xallet data to be published to IPFS.

An adapter may provide:

- `upstreamKey`: the provider's stable object/message key when it is available
  across adapter implementations;
- `identity`: an explicit normalized semantic identity object;
- `occurredAt`: the provider event time, distinct from local receipt time.

The content identity recipe is versioned:

```json
{
  "schema": "xallet.event-content/v1",
  "entityId": "entity-1",
  "provider": "whatsapp",
  "providerAccountId": "+234...",
  "eventType": "message",
  "upstreamKey": "optional stable WhatsApp message key",
  "identity": {
    "channelId": "canonical conversation",
    "senderId": "canonical sender",
    "occurredAt": "provider timestamp",
    "text": "normalized text"
  }
}
```

When `upstreamKey` is present, it is the strongest event identity and the
adapter-specific event ID is retained only as an alias. Otherwise an explicit
`identity` object is used. If neither is supplied, Xallet derives a conservative
identity from normalized channel, sender, event type, provider timestamp, and
text fields. If there is not enough stable information, Xallet does not perform
semantic deduplication and keeps the observation distinct.

Provider accounts are logical identities keyed by entity, provider, and
provider account ID. `adapterId` belongs to each account binding, allowing
different desktop and cloud adapter implementations to attach to the same
account. A binding also records the account ID in that adapter's local format,
so `+234...` and `234...@s.whatsapp.net` can resolve to the same logical
WhatsApp identity only through an explicit trusted binding.

## Persistence and routing boundary

- `canonical_events` stores one canonical event per content ID.
- `event_observations` stores every adapter observation, provider-event alias,
  binding, node, payload CID, and original normalized body.
- `deliveries` uses `contentId + routeId` as its idempotency boundary.
- replicated observations are independently resolved to the same content ID.
- edits, reactions, receipts, and deletes are separate canonical events and may
  reference another content ID through their semantic identity.

This is exact, deterministic deduplication—not fuzzy similarity matching.
Uncertain observations remain separate so Xallet never suppresses a legitimate
repeated action merely because two messages look alike.

## Implementation sequence

1. Make account resolution adapter-independent and move adapter identity to
   account bindings.
2. Add CIDv1 generation and canonical semantic identity construction.
3. Persist canonical events and expanded observations through embedded
   migrations.
4. Route and replicate observations by content ID; make deliveries idempotent
   by content ID and route.
5. Expose content, payload, and observation identities in shared types and the
   desktop delivery/event views.
6. Test different adapters, different provider event IDs, payload variation,
   repeated-message safety, upstream keys, semantic identity, replication, and
   restart persistence.
