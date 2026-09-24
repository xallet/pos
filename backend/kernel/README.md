# Xallet Kernel

This is the target scope for the neutral Xallet authority: Entity, Profile,
Identity, Node, trust, graph, grants, approvals, audit, event routing, and
composition reconciliation.

The current implementation is still being extracted from
`backend/internal/runtime`. New provider-specific behavior must not be added
there; extracted code belongs in a scoped component and communicates through
`backend/protocol` over IPC or RPC.

The neutral graph contract is in `graph.go`. It owns the identities and
composition rules for Packages, live Worker instances, Manager-created
Containers, and the canonical relationship vocabulary. Runtime adapters may
project richer observations into this graph, but provider-specific records
remain outside the kernel until they have a neutral contract of their own.
The validated Package execution chain is Organizer → Manager → Builder →
Worker; a Manager may additionally create a Container that contains a Worker.
Packet edges are equally deliberate: Organizer Packages observe Packets, while
Packages and Workers may use them. A Packet never becomes a Package, Worker, or
Container through graph validation.

Durable Entity, Profile, managing Identity, account-link, grant, approval,
operation, and audit record shapes are defined in the kernel as well. Provider
implementations and Package processes remain outside this scope.

`identity_store.go` defines the persistence seam for Entity, account-link, and
account-binding records. Runtime validation, trust checks, audit entries, and
provider-event routing remain above that seam; SQLite is only the current
adapter.

`authorization_store.go` defines the corresponding seam for grants, routes,
and route/grant candidate joins. The runtime supplies the account and event
context, while the kernel continues to make the grant-filtered delivery
decision.

`profile_store.go` defines the transactional profile aggregate boundary for
public Entity seed metadata, Profile, managing Identity, membership rows, and
protected legacy recovery storage material. Recovery phrases, passphrases,
private key derivation, bundle encryption, and recovery policy remain
runtime-only concerns.

`event_store.go` defines the persistence boundary for canonical events,
observations, channel replay, and quarantine. Event identity and routing remain
policy decisions; provider payload execution remains outside the kernel.

`delivery_store.go` defines the persistence boundary for durable delivery
records, state mutations, and atomic queue claiming. Approval transitions,
endpoint selection, signing, retry policy, and network execution remain
runtime behavior around that boundary.

`audit_store.go` defines the persistence boundary for normalized audit entries.
The runtime chooses which policy transitions produce an entry, while the
adapter owns only durable storage and bounded reads.

`load_authorization_store.go` defines the persistence boundary for Worker Load
and Pocket grants and approvals. Grant matching, approval policy, coordinator
authority, audit, and replication decisions remain runtime policy around the
neutral records.

`operation_store.go` defines the persistence boundary for user-visible
control-plane operations. Runtime handlers still decide valid transitions and
completion semantics; the adapter stores the normalized operation result.

`observation_grant_store.go` defines the persistence boundary for Package
observation grants and scoped lookup. Trust, active-composition membership,
and the decision to admit detailed observations remain runtime policy.

`external_observation_store.go` defines the opaque review boundary for facts
from untrusted or non-selected Packages. The kernel preserves provenance and
timestamps without interpreting that payload or admitting it to the trusted
Computer graph.

`execution_lease_store.go` defines the shared coordination boundary used by
Load execution and event delivery. The adapter owns conditional lease claims
and releases; action-specific authority and replication remain runtime policy.

`passkey_store.go` defines the opaque identity-authentication persistence
boundary for credentials, one-shot ceremonies, and hashed sessions. WebAuthn
verification and recovery/passkey policy remain runtime-specific.

`computer_inventory_store.go` defines the durable Computer observation
boundary. The kernel owns the Node/Entity envelope and observation timestamp;
the runtime validates the Package graph and adapts its versioned payload to
SQLite or another persistence implementation.

`pocket.go` defines the neutral Pocket Item contract. Runtime Pocket records
may carry provider-specific runner configuration, but persistence first passes
their portable identity, core Packet uses, and desired status through this
Kernel validation. Worker, Container, and Virtualizer Items derive live Load
intents; Network, Storage, Display, and Organizer Items remain control state
rather than being mistaken for Loads.

`link_store.go` defines the durable Link control boundary. Binding and command
records carry only routing identities and opaque payloads; runtime owns
context eligibility, approval, signatures, capability checks, and command
policy. A browser extension is one Package that can use this boundary, not a
kernel concept.

`node_endpoint_store.go` defines the durable endpoint boundary used for
delivery, replication, and peer handoff. URL safety, Node trust, endpoint
selection, and delivery effects remain runtime policy; SQLite is an adapter.

`route_lease.go` and `route_lease_store.go` define the neutral replicated
reservation and persistence boundary for entity-visible Pocket routes. Route
derivation, expiry interpretation, peer trust, and gateway admission remain
runtime policy.

`load_observation_store.go` defines the durable observation boundary for
Workers running on host Nodes. The kernel record carries neutral status,
identity, timing, and opaque JSON diagnostics; runtime owns host validation,
privacy projection, freshness, and placement meaning. Its compact summary
projection supports Computer monitoring without exposing host-private details.

`load_state_store.go` defines the kernel-owned final state boundary for a local
Worker Load. Desired status, observed status, selected Builder identity,
and health status are persisted as neutral fields;
runtime-private process, VM, log, and provider diagnostics remain in the
runtime snapshot. Runtime reconciliation writes this contract, and restores
from it before exposing Load state to interfaces.

`remote_load_store.go` defines the neutral idempotent receipt boundary for
signed host-to-host Worker commands. Runtime performs signature, trust,
placement, approval, and activation policy; the store records the accepted
command and its lifecycle status.

`load_placement_store.go` defines the neutral durable placement declaration
for a Worker. Candidate selection, execution Package/engine admission, Node
trust, and failover decisions remain runtime policy.

`entity_ingress_store.go` defines the neutral Entity ingress declaration.
Runtime validates the public route shape and TLS mode, chooses healthy
endpoints, and performs the proxy operation.

`worker_handoff_store.go` defines the durable neutral receipt for moving a
Worker between trusted Nodes. Runtime keeps handoff authorization, stage
transition admission, checkpoint validation, and source/target execution.

`peer_gateway_receipt_store.go` defines the one-time replay-protection
boundary for signed peer gateway requests. Only a hashed signature and route
identities are persisted; request verification remains runtime policy.

`load_replica_store.go` defines the durable membership boundary for a
cross-host Worker replica set. Runtime retains scaling limits, placement
selection, and the join from replica identities to placement records.

`remote_load_log_nonce_store.go` defines the one-time-use boundary for signed
remote Worker-log requests. Runtime retains source trust, placement matching,
approval, and log collection policy.

`ProfileStore` also exposes the narrow active managing-Identity read needed by
WebAuthn. Identity selection remains a profile/runtime concern; the adapter
only performs the scoped persistence query.

Node identity, peer roles, placement, trust, and product-facing topology
records are also neutral kernel records. The runtime may add a Computer
observation or local signing credential around them, but those host/provider
details do not become part of the kernel node contract.

The append-only replication event, batch, result, and peer-cursor records are
neutral kernel contracts too. `replication.go` also owns deterministic generic
version ordering and explicit revision precedence; runtime adapters retain
payload validation and resource materialization.

Normalized channel events, routes, deliveries, canonical identities,
observations, quarantine records, and delivery envelopes are neutral kernel
contracts. Adapters produce events; the runtime still owns persistence and
delivery execution while those policies are being extracted.

`event_routing.go` owns the pure delivery decision: route/grant matching,
field projection, approval status, deterministic idempotency, and envelope
construction. The runtime supplies persisted records and stores the resulting
plan; it does not recreate those policy decisions.

`event_identity.go` owns semantic-event and observed-payload identity, including
the deterministic CID construction and conservative identity rules.

`reconciliation.go` owns restart-policy defaults, retry admission, backoff,
and due-time decisions. Managers and Workers still perform start, stop, probe,
and recovery operations after the kernel returns a decision.

`worker_reconciliation.go` combines those decisions into one provider-neutral
Worker lifecycle step. It receives only desired state, observed liveness,
health counters, recovery policy, launch-in-progress state, and an optional
normal or unexpected termination observation, then returns `start`, `restart`,
`wait`, `stop`, `probe`, `fail`, or `noop`. An in-progress launch is never
started a second time, while a confirmed running Worker may still be probed
for health. Process, OCI, virtualizer, and standalone Worker runtimes consume
that decision through their selected Package boundary;
they do not implement separate recovery policy. Runtime scheduling only
persists the retry time after this decision has admitted recovery, so a
`never` policy or exhausted retry budget cannot be bypassed by an error path.

`control_events.go` owns the durable control-event and Node-sync batch shapes
used by subscriptions and replication; runtime storage and transport adapters
consume those neutral records.

`control_event_store.go` defines the storage seam for listing, waiting on, and
ingesting those records. The current runtime snapshot store implements it, but
the control surface can be moved to another persistence or sync adapter without
changing the kernel contract.

`replication_store.go` defines the corresponding persistence seam for append,
listing, resource-version conflict metadata, and peer cursors. The current
SQLite adapter implements that seam; runtime domain handlers remain responsible
for validating and materializing replicated resource bodies.
Package state is handled by the kernel-owned `StateBroker`. It accepts the
`xallet.package.v1` transport envelope carrying a namespaced state operation;
the broker binds the request to the Package identity assigned by the host and
never exposes the underlying store.

Capability resolution is represented by `resolution.go`. The kernel selects an
eligible Package and records a safe trail through the Computer Node, Manager,
Builder, Container, and Worker identities supplied by the host's neutral graph
projection. It also evaluates the portable Package version constraint supplied
by Pocket intent, using only the bounded numeric release token from an observed
Package version. Unknown versions are rejected rather than treated as ready.
Provider adapters do not participate in this decision contract.

Authorization binding is represented by `authorization.go`. The kernel binds a
decision to the exact Package action, capability, Node, Worker, Container, and
approval reference before the host sends it across the Package protocol. A
Package receives only the resulting `AuthorizationContext`; grants, approval
records, and audit storage remain kernel-owned.

Execution admission is represented by `execution.go`. The host supplies a
neutral candidate projection, and the kernel first resolves the requested
Package capability to an eligible Node before binding authorization. A
resolved-but-pending decision is returned without permitting the host to
invoke the Package. The runtime records the safe resolution trail as an audit
entry before any Worker Package operation crosses the transport boundary.

Worker handoff admission is represented by `worker_handoff.go`. The kernel
allows only an explicitly authorized target Node and an opted-in handoff mode:
stateless Workers may use declarative restart handoff, while stateful Workers
require an enabled checkpoint policy and a Worker Package that exposes both
checkpoint export and import. The plan is a safe RPC decision; it does not
move processes, host paths, credentials, or provider payloads.
