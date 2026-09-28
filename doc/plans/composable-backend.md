# Composable Backend Todo Plan

Status: in progress.

This plan turns Xallet into a composable backend for the Computer software
graph. `xalletd` remains the small authority and coordination kernel; the
capabilities that make a Computer useful are installed and composed as
Packages.

Composability applies to the repository as well as to runtime activation. Code
that belongs to one Package, Interface, Transport, or kernel concern must live
in that project's directory. Cross-project behavior is expressed through an
explicit IPC or RPC contract; projects must not reach into one another's
private Go packages, databases, filesystem state, or implementation types.

The canonical software vocabulary is defined in
[Software Package Model](../software-package-model.md):

```text
Package
├─ Organizer
├─ Manager
├─ Builder
└─ Worker

Manager → Container → Worker
Organizer → Manager → Builder → Worker
```

## Outcome

An Xallet installation should be assembled from a composition profile. A
minimal runtime can provide identity, trust, graph state, events, and plugin
supervision. A desktop runtime can add display, browser, filesystem, and
approval Packages. A server runtime can add HTTP, sync, container, and
provider Packages without carrying desktop functionality.

```text
Composition profile
        ↓
Package registry and resolver
        ↓
xalletd kernel + installed Packages
        ↓
Computer graph, capabilities, Workers, events, and audit
```

## Kernel boundary

The kernel owns only the concerns that must be consistent across every
installation:

- [x] Entity, Profile, Identity, Node, and Peer identity. Entity, Profile,
  managing Identity, account-link, Node, Peer, topology, trust, and placement
  records now live in `pkg/backend/kernel`; local signing credentials and Node
  observation details remain platform/runtime adapters by design, while
  neutral membership, peer-class, and trust admission is kernel policy.
- [x] Trust, grants, approvals, and audit records. Grants, operation records,
  approvals, and audit records now live in `pkg/backend/kernel`. Kernel policy owns
  provider-account, observation, Worker Load, and Pocket Grant construction,
  scope matching, terminal revocation, approval creation/reuse, exact
  action/placement binding, coordinator decisions, Package observation trust,
  Node membership/class/trust admission, a closed audit-event selection, and
  the privacy-safe durable detail projection. Runtime adapters submit audit
  candidates and retain persistence effects; delivery orchestration remains in
  the runtime, while permitted outbound HTTP execution is a selected Worker
  Package.
- [x] Package, Worker, Container, and relationship graph.
- [x] Capability resolution and authorization. The kernel owns deterministic
  Package/Node resolution, safe resolution trails, decision binding, and
  execution admission. Runtime adapters supply only neutral graph candidates,
  persisted decisions, and the selected Package invocation; provider code
  cannot participate in or bypass the decision.
- [x] Event routing, subscriptions, and normalized event identity. Kernel owns
  canonical identity, source admission, grant-filtered route plans, delivery
  transitions/retry/endpoint selection, and the closed privacy-safe control
  event stream. Runtime retains SQLite/cursor waiting, signing, transport, and
  selected Package invocation as adapters; a selected event-consumer Worker
  performs the bounded outbound HTTP effect.
- [ ] Desired-state reconciliation and Worker lifecycle coordination. Kernel
  now owns restart policy decisions; lifecycle orchestration remains runtime
  work.
- [ ] Namespaced state storage and secret references.
- [ ] Plugin discovery, installation, health, and supervision.
- [ ] Node replication, synchronization, and placement decisions. Neutral
  replication records and deterministic generic version ordering now live in
  the kernel; persistence, sync transport, and resource-specific placement
  execution/validation remain runtime work.

The kernel must not contain provider-specific Docker, Podman, Homebrew,
browser, virtualizer, display, cloud, or account implementation.

### Completion audit — 2026-09-26

The Package-composition, repository-boundary, transport, profile, discovery,
observation, execution, and client/API phases meet their recorded acceptance
checks. Phase 3's provider-network extraction is also complete: composed
native network effects belong to selected Packages, while core Interface,
registry, and authenticated Node transport remain kernel transport concerns.

The overall plan is not complete yet. The unchecked kernel-boundary items
above are substantive, not stale bookkeeping. Their remaining orchestration
and persistence implementations are still under `pkg/backend/internal/runtime`:

- desired-state and Worker lifecycle orchestration remain in the Supervisor
  and Pocket controller;
- durable namespaced state and secret-reference persistence remain runtime
  adapters around the kernel state contracts;
- Package discovery, installation state, health, and process supervision
  remain runtime host responsibilities awaiting their final kernel host
  boundary;
- replication persistence/transport coordination and resource-specific
  placement validation remain runtime adapters around kernel records and pure
  ordering decisions.

Identity/trust and audit are now complete kernel boundaries. Platform key
custody and signature verification correctly remain runtime adapters. Runtime
audit callers submit candidates to `kernel.AuditService`; the kernel alone
selects durable transition kinds and strips arbitrary payloads, messages,
errors, native paths, network addresses, provider remotes, and secret material.
Literal runtime audit kinds are statically checked, and finite dynamic event
families have explicit kernel coverage.

Event routing and subscriptions are now a complete kernel boundary. The kernel
admits provider/account sources, plans grant-filtered deliveries, owns approval,
retry, lease-deferral, waiting-target, and endpoint-selection decisions, and
selects/projects control events before persistence or Node synchronization.
SQLite queues and cursors, authenticated transport, signing, selected Worker
invocation, and Host enforcement correctly remain adapters.

The next completion gate is desired-state reconciliation and Worker lifecycle
coordination: move lifecycle transition and coordination decisions behind
kernel services while retaining Package invocation, host process effects, and
persistence mechanics as adapters.

## Repository boundaries

The target backend layout is:

```text
pkg/backend/
  kernel/                         # Entity, trust, graph, events, audit, reconcile
  protocol/                       # versioned wire contracts and schemas
  transport/
    ipc/                          # local Unix socket / named pipe transport
    rpc/                          # authenticated remote peer transport
  components/
    organizers/
      shell/
      display/
      virtualizer/
      virtualizer-observer/
      process-observer/
      display-observer/
      display-organizer/
    managers/
      browser/
      software-probe/
      installer/
      installer-observer/
      oci-observer/
      container/
    builders/
      toolchain-observer/
      node/
      python/
    workers/
      provider-name/
  interfaces/
    http/
    acp/
    cli/
  sdk/                            # deliberately named public Package SDKs
    provideradapter/
  cmd/                            # thin executable entrypoints only
```

The existing `pkg/backend/internal/runtime` package is the migration source. New
code should be placed in its final scope immediately; do not add another
provider-specific subsystem to the monolith. During the migration, the
current runtime package may host kernel code temporarily, but every extracted
Package must lose its direct dependency on kernel internals before the move is
considered complete.

Directory rules:

- [x] `kernel` owns durable authority and neutral domain types only.
- [x] `protocol` owns wire DTOs, schemas, versioning, and error contracts.
- [x] `transport` owns framing, connection, authentication, timeout, and
  stream lifecycle.
- [x] `components` own provider mechanics and Package-specific observation or
  actions. Each direct component directory is checked as an independent
  Package scope; shared protocol handlers are promoted to public SDKs instead
  of being imported from a sibling component.
- [x] `interfaces` translate external HTTP, ACP, WebSocket display, CLI, or
  client requests into protocol calls; the standalone VNC/RDP/SPICE gateway
  now lives under `pkg/backend/interfaces/vncgateway` rather than a private
  display implementation path.
- [x] `cmd` contains startup wiring and process entrypoints, not business
  logic. Package entrypoints, `xalletd`, ACP, and the development `xpost`
  command compose scoped Packages and Interfaces; durable behavior remains in
  those projects or the runtime kernel adapter.
- [x] A Package may depend on `protocol` and explicitly documented public SDKs,
  such as `github.com/xallet/xallet/sdk/provideradapter`, but never
  on another Package's private implementation directory.
- [x] Shared code is promoted into `protocol`, `transport`, or a deliberately
  named public SDK; it is not shared by copying or reaching through internals.

- [x] Builder and installer Manager Package protocol handlers live in the
  public `github.com/xallet/xallet/sdk/builderpackage` and `github.com/xallet/xallet/sdk/installerpackage` SDKs.
  Generic and scoped Package components now depend on those SDKs directly,
  while the boundary checker rejects cross-component implementation imports.
- [x] Registry Package definitions are declarative: `driver` selects a
  reusable implementation and `config` supplies Package-owned configuration.
  Builder and installer Manager families now share their driver entrypoints;
  the build helper compiles each unique referenced driver rather than one
  binary per Package definition. See
  [Declarative Package Composition](../declarative-package-model.md).

## Implemented in the current slice

- [x] Package roles are represented in plugin manifests and handshake
  descriptors.
- [x] Package requirements, capabilities, permissions, and platform metadata
  can travel through the plugin descriptor.
- [x] `RuntimeComposition` manifests can select plugin Packages and required
  capabilities, including dependency resolution and an explicit kernel-only
  composition.
- [x] `xalletd` resolves and activates the selected composition at startup.
- [x] Package activation resolves each requested capability through the kernel
  resolver with the manifest-declared role; provider selection no longer
  depends on composition order.
- [x] Pocket Organizer selection in an explicit composition resolves the
  requested `organizer.apply` or `organizer.remove` capability with the
  Organizer role through the kernel; provider/component names only narrow the
  candidate set. Direct registry lookup remains development-only.
- [x] Package observation selection uses the same capability/role resolver for
  Builder, Manager, and Organizer observers; fixed IDs remain only as the
  unconfigured development lookup path.
- [x] Explicitly active Packages are projected into each local Computer's
  `HostRuntimeInventory.Packages` graph with their roles, version, provided
  capabilities, active status, and Package provenance; they are therefore
  available to the same graph consumers as observed host software.
- [x] Provider Organizer command mappings for Cloudflare, Kubernetes,
  Terraform, and Vercel live under scoped component Packages; their `cmd`
  projects contain only transport startup.
- [x] Registry and Pocket runner classification is provider-neutral. Deployment
  shape is declared as `deploy-command`, while provider and component identity
  are explicit Package metadata; `xalletd` does not infer deployment behavior
  from names such as Cloudflare or Vercel.
- [x] `GET /api/registry/composition` exposes the active composition and
  Package set.
- [x] The public capability view reports active Packages rather than every
  Package available in the registry.
- [x] Plugin and composition schemas, examples, and resolver tests are in
  place.
- [x] Minimal, desktop, guest, server, and development composition profile
  examples live under `infra/registry/compositions/`.
- [x] Neutral Package wire types live under `pkg/backend/protocol`.
- [x] Neutral Package, Worker, Container, and graph validation contracts live
  under `pkg/backend/kernel`; runtime inventory projects into them before it is
  persisted.
- [x] Durable Entity, Profile, managing Identity, account-link, grant,
  approval, operation, and audit record shapes live under `pkg/backend/kernel`;
  `internal/runtime` keeps migration aliases while persistence migrates.
- [x] Entity, account-link, and account-binding CRUD is consumed through the
  kernel `IdentityStore` boundary. Kernel policy owns account normalization,
  Node trust, provider-event source admission, and route scope; runtime retains
  persistence, projected audit/control effects, and provider mechanics while
  SQLite remains an adapter.
- [x] Grant and route CRUD, replication materialization, route/grant candidate
  joins, and delivery route lookups are consumed through the kernel
  `AuthorizationStore` boundary. Kernel policy owns provider-account Grant
  normalization, active-account scope, terminal revocation, replication merge,
  and Route construction; delivery orchestration remains runtime-owned while
  the selected Worker owns outbound HTTP execution.
- [x] Profile establishment, Profile reads, public Entity seed metadata, and
  recovery descriptor/security reads use the transactional kernel
  `ProfileStore` boundary; recovery import now submits protected recovery
  material through the same transaction, while phrase derivation, bundle
  encryption, and passkey-specific identity operations remain specialized
  runtime flows.
- [x] Canonical event, observation, channel replay, and quarantine persistence
  use the kernel `EventStore` boundary; normalized event identity and routing
  policy remain separate from runtime provider transport and delivery effects.
- [x] Durable delivery creation, reads, replication upserts, and atomic queue
  claiming and runtime delivery-state mutations use the kernel
  `DeliveryStore` boundary. Kernel policy owns approval/retry transitions,
  bounded attempt outcomes, lease deferral, waiting-target state, and trusted
  endpoint selection. Runtime retains queue persistence, signing, and selected
  Package invocation; the HTTP Delivery Worker performs the permitted network
  request.
- [x] Audit entry writes and bounded Entity-scoped reads use the kernel
  `AuditStore` boundary. `AuditService` owns the closed transition selection,
  candidate validation, and privacy-safe detail projection before persistence;
  runtime adapters only submit candidates and provide the store.
- [x] Worker Load and Pocket grant/approval reads, writes, and lookup-by-action
  use the kernel `LoadAuthorizationStore` boundary. Pure kernel policy now owns
  grant normalization and terminal revocation, exact action/placement matching,
  automatic/every-time approval creation and reuse, and coordinator-only
  decisions; runtime adapters retain Entity/Node lookup, persistence,
  replication, and audit emission.
- [x] User-visible control-plane operation creation, updates, reads, and
  Entity-scoped listing use the kernel `OperationStore` boundary; transition
  validation and completion semantics remain runtime-owned.
- [x] Package observation-grant reads, scoped lookup, creation, and updates use
  the kernel `ObservationGrantStore` boundary. Kernel policy owns Package trust
  levels, Grant construction, active-composition admission, Entity/Node scope,
  and the summary/detailed/external decision; runtime supplies the selected
  Package projection and persistence adapter.
- [x] Opaque external observation listing and persistence use the kernel
  `ExternalObservationStore` boundary; payload interpretation and trusted
  Computer-graph admission remain runtime-owned policy.
- [x] Shared execution-lease reads, conditional claims, releases, and
  replication materialization use the kernel `ExecutionLeaseStore` boundary;
  Load and delivery authority remain runtime-owned policy.
- [x] Passkey credential, one-shot ceremony, and hashed identity-session
  persistence use the kernel `PasskeyStore` boundary; WebAuthn verification and
  recovery/passkey policy remain runtime-owned.
- [x] Durable Computer inventory persistence uses the kernel
  `ComputerInventoryStore` boundary; runtime validates the Package/Worker/
  Container graph and adapts the versioned observation payload to SQLite.
- [x] Link context bindings and Link command queue persistence use the kernel
  `LinkBindingStore` and `LinkCommandStore` boundaries; runtime retains
  context eligibility, approval, signature, capability, and command policy.
- [x] Node endpoint persistence and delivery status updates use the kernel
  `NodeEndpointStore` boundary. Runtime retains URL safety, endpoint status
  persistence, and replication effects; kernel delivery policy owns Node trust
  and deterministic endpoint selection; the selected HTTP Delivery Worker owns
  the bounded network effect.
- [x] Replicated Pocket route leases use the neutral kernel `RouteLease` record
  and `RouteLeaseStore` boundary; runtime retains route derivation, expiry
  interpretation, peer trust, and gateway admission.
- [x] Global and Pocket-scoped route-lease reads use typed Interface Package
  handlers. Pocket routes validate the requested Pocket before exposing the
  provider-neutral lease projection; route derivation and gateway admission
  remain kernel/runtime concerns.
- [x] Load detail, status, logs, desired-state, and lifecycle action reads and
  writes use typed Interface Package handlers. Provider-specific placement,
  remote log ingestion, VM, replica, and authorization operations remain behind
  the Load subtree fallback until their contracts are extracted.
- [x] Provider-neutral Load placement, candidate, observation, failover
  assessment, and replica-read projections use typed Interface Package
  handlers. Placement mutations and replica scaling remain behind the
  operation fallback because they still coordinate approvals and providers.
- [x] Host and replicated Worker observations use the kernel
  `LoadObservationStore` boundary, including a reduced Computer-monitor
  projection and the selected `builderPackageId`; runtime retains Node
  validation, privacy filtering, freshness, placement state, and lifecycle
  policy.
- [x] Final local Worker desired/observed state uses the kernel
  `LoadStateStore` boundary. Runtime keeps private process, VM, log, and
  provider diagnostics in its snapshot, while the kernel record owns desired
  status, observed status, selected Builder identity, and health status; restore
  makes the kernel record authoritative.
- [x] Accepted host-to-host Worker command receipts use the neutral kernel
  `RemoteLoadCommandStore` boundary; runtime retains signature, trust,
  placement, approval, activation, and lifecycle policy.
- [x] Worker placement declarations use the neutral kernel
  `LoadPlacementStore` boundary; runtime retains candidate selection,
  execution Package/engine admission, Node trust, and failover policy.
- [x] Entity ingress declarations use the neutral kernel `EntityIngressStore`
  boundary; runtime retains route-shape/TLS validation, healthy endpoint
  selection, and proxy effects.
- [x] Worker handoff receipts and checkpoint references use the kernel
  `WorkerHandoffStore` boundary; runtime retains authorization, stage
  transition admission, checkpoint validation, and execution effects.
- [x] Signed peer gateway replay receipts use the kernel
  `PeerGatewayReceiptStore` boundary; runtime retains signature verification,
  peer trust, route admission, and request effects.
- [x] Cross-host Worker replica membership uses the kernel `LoadReplicaStore`
  boundary; runtime retains scaling limits, placement selection, and joins
  replica identities to `LoadPlacementStore` records.
- [x] Signed remote Worker-log nonces use the kernel
  `RemoteLoadLogNonceStore` boundary; runtime retains source trust, placement
  matching, approval, and log collection policy.
- [x] WebAuthn's active managing-Identity lookup uses the kernel
  `ProfileStore` boundary; passkey verification remains in the runtime and
  profile identity selection stays entity-scoped.
- [x] Neutral Node, Peer, topology, and replication cursor/event records live
  under `pkg/backend/kernel`; runtime keeps aliases while persistence and merge
  policy migrate.
- [x] Neutral normalized event, route, delivery, canonical identity,
  observation, quarantine, and delivery-envelope records live under
  `pkg/backend/kernel`; provider event production and delivery orchestration
  remain runtime adapters, while outbound HTTP execution is a selected Worker.
- [x] Kernel event-routing policy plans grant-filtered deliveries, approval
  status, deterministic idempotency, and envelopes; runtime persists the
  resulting plan and orchestrates delivery; a selected Worker performs the
  permitted outbound request.
- [x] Deterministic event-content identity and payload CID generation live in
  `pkg/backend/kernel`; runtime retains only a thin migration wrapper for existing
 tests and callers.
- [x] Kernel reconciliation owns restart-policy normalization, retry
  admission, backoff, and due-time decisions; runtime keeps lifecycle effects
 in the owning Manager or Worker.
- [x] Neutral control-event subscription and Node-sync batch records live under
  `pkg/backend/kernel`; runtime keeps persistence and sync transport adapters.
- [x] Control-event listing, cursor waiting, and sync ingestion are consumed
  through the kernel `ControlEventStore` boundary; the current runtime Store
  remains the concrete persistence adapter. Kernel policy selects the closed
  event-kind set, projects kind-specific privacy-safe payloads, and owns source
  trust, Entity scope, replay/provenance, and cursor advancement; arbitrary
  Worker/provider data and full account bindings cannot enter this stream.
- [x] Generic replication conflict ordering lives under `pkg/backend/kernel`; the
  runtime adapter supplies persisted versions while the kernel also decides
  explicit revision precedence; payload validation remains runtime-owned.
- [x] Replication event storage, resource-version metadata, and peer cursors
  are consumed through the kernel `ReplicationStore` boundary; SQLite is now a
  runtime persistence adapter while domain payload materialization remains
  outside the kernel storage contract.
- [x] A local Unix-socket IPC transport with request validation, deadlines,
  message limits, and secure socket permissions lives under
  `pkg/backend/transport/ipc`.
- [x] Canonical Package relationships are defined in `pkg/backend/protocol`,
  carried by plugin manifests and handshake descriptors, and validated by the
  registry schema.
- [x] Plugin descriptors declare observation, action, reconciliation,
  interface, event-source, event-consumer, storage, and transport surfaces;
  requests carry the selected surface and scoped execution identity.
- [x] Signed outbound event delivery crosses the `event-consumer` surface to
  the declarative `xallet.io/http-delivery` Worker. The kernel retains route
  selection, filtering, signing, retry, audit, and durable state; the Worker
  receives only a bounded envelope and an exact Host Broker network permit.
- [x] Package state uses namespaced `state.get`, `state.put`, and
  `state.delete` operations through the normal Package transport envelope;
  the kernel-owned broker binds state access to the calling Package.
- [x] Structured capability-scoped secret references are declared by manifests
  and descriptors; only references cross the wire, never secret values.
- [x] Persistent Packages that need a per-operation value use the separate
  `xallet.secret-delivery.v1` transport: a declared static delivery reference,
  private startup session, opaque one-time handle, exact Package binding, and
  bounded in-memory expiry keep values out of normal Plugin envelopes. The OCI
  Manager is the first consumer; see
  [ADR 0003](../adr/0003-runtime-secret-delivery.md).
- [x] The Package host reports configured, starting, ready, stopped, and failed
  lifecycle states with health, restart/failure counts, and safe timestamps.
- [x] Worker recovery preserves desired state across bounded retry backoff and
  records a host-owned quarantine reason after the configured retry limit;
  explicit lifecycle control clears quarantine.
- [x] The public plugin contract is exposed from `pkg/backend/protocol/plugin`, and
  long-running Packages can reuse a persistent local IPC connection through
  `pkg/backend/transport/ipc`.
- [x] Registry-selected standalone Packages use persistent local IPC rather
  than one-shot stdio. Browser, Computer, Display, Filesystem, Installer,
  OCI, Process, Shell, Toolchain, Virtualizer, Worker, and provider Package
  entrypoints all expose the same supervised endpoint; a multi-Package
  acceptance test verifies handshake, health, and endpoint cleanup.
- [x] `transport.PackageClient` gives memory, local IPC, and authenticated RPC
  callers the same Package-facing client contract; cross-transport tests run
  one handler through all three boundaries.
- [x] The HTTP Interface Package contract lives under
  `pkg/backend/interfaces/http`; xalletd attaches its public API through a narrow
  authentication-aware facade.
- [x] The V1 HTTP Interface Package owns the `/v1/composition` route and its
  response envelope, `/v1/activity` with its collection envelope, and the
  `/v1/capabilities`, `/v1/capabilities/explain`, and
  `/v1/operations/{id}` routes, plus read-only `/v1/connections` routes.
  It now also owns `/v1` metadata, `/v1/openapi.json`, `/v1/connections`
  mutations, and `/v1/permissions` CRUD.
  Runtime supplies only public composition, activity, capability, operation,
  connection and permission projections plus pairing action results; V1
  Pocket, Load, Worker Handoff, Computer, and Entity/Profile routes now use the
  same public facade boundary. Entity recovery, security, and passkey actions
  preserve their endpoint-specific response shapes through the Interface
  Package action result contract.
- [x] ACP bridge, router, framing, and event-sink implementation lives under
  `pkg/backend/interfaces/acp`; its `cmd` project is launcher wiring only.
- [x] SQLite schema evolution is scoped to the PHP
  `pkg/backend/components/workers/database-migrator` Worker and invoked by
  `xalletd` through `xallet.database.v1` JSON-lines IPC.
- [x] The first standalone Builder Package,
  `xallet.io/toolchain-observer`, accepts explicitly configured local
  interpreter, runtime, and compiler candidates and returns normalized Package
  observations through the public plugin protocol.
- [x] Builder observation is now additive across selected Packages. The
  `builder.observe.<family>` scope convention is established and the first
  specialized `xallet.io/python-builder`, `xallet.io/node-builder`,
  `xallet.io/go-builder`, `xallet.io/rust-builder`, `xallet.io/java-builder`,
  `xallet.io/php-builder`, `xallet.io/bun-builder`, and
  `xallet.io/deno-builder`, `xallet.io/perl-builder`, `xallet.io/ruby-builder`,
  `xallet.io/lua-builder`, `xallet.io/dotnet-builder`, and
  `xallet.io/kotlin-builder`, `xallet.io/gcc-builder`,
  `xallet.io/clang-builder`, `xallet.io/swift-builder`, and
  `xallet.io/zig-builder` Packages own Python, Node.js, Go, Rust, Java, PHP,
  Bun, Deno, Perl, Ruby, Lua, .NET, Kotlin, GCC, Clang, Swift, and Zig
  observations; xalletd merges generic and scoped Builder facts while
  retaining observation provenance.
- [x] The generic Package Observer Organizer driver observes registry-defined
  software candidates and returns normalized Package facts without local
  application paths. Candidate identities, related Packages, and relationships
  come from independently selected registry Packages; no software-family
  catalog is embedded in xalletd.
- [x] `xallet.io/installer-observer` observes installer Manager Packages,
  installed software, and normalized `provides` relationships through the
  public observation contract.
- [x] `xallet.io/installer-manager` owns typed package verification,
  installation, removal, upgrade, and listing actions through
  `xallet.installer.v1`; the kernel uses it for approved Builder prerequisite
  installation when selected.
- [x] Provider-specific Link execution is formalized as the
  `xallet.link.v1` Link-peer boundary. The kernel retains binding,
  authorization, expiry, signatures, command state, and audit; each Link
  Package retains its provider API execution.
- [x] `xallet.io/oci-observer` observes Docker, Podman, and Apple Container as
  Manager/Builder Packages while keeping engine health and Container state in
  their own runtime observations.
- [x] `xallet.io/oci-manager` serves Container lifecycle and engine inventory
  through persistent local Package IPC. All standalone registry Package
  manifests now use local IPC, including stateless browser, filesystem,
  installer, process, shell, toolchain, virtualizer, and OCI observers; the
  ACP Interface Package retains its external stdio mode, while stdio for
  standalone Packages remains only a direct development fallback when no IPC
  endpoint is supplied.
- [x] `xallet.io/virtualizer-observer` observes virtualizers as
  Organizer Packages that provide guest Computer capabilities.
- [x] `xallet.io/virtualizer-organizer` owns declared virtualizer lifecycle
  commands through `xallet.virtualizer.v1`; direct host command execution is
  no longer the default path. The same Organizer Package now owns typed VM
  disk creation, inspection, resize/delete, snapshot actions, and local
  machine start/stop/status, including qemu-img and hypervisor mechanics.
  Package-owned VM state records the Organizer and machine identities so
  restart reconciliation re-enters `machine.status` through the Package
  instead of inspecting a native host PID.
- [x] `xallet.io/process-observer` owns native host process observation through
  `xallet.process.v1`; only the normalized process count, status, and timestamp
  enter the Computer graph.
- [x] `xallet.io/computer-observer` owns placement-safe CPU, memory, network,
  platform, and containerization observation through `xallet.computer.v1`;
  explicit compositions without it do not run the direct host probe.
- [x] `xallet.io/display-observer` owns host display readiness observation
  through `xallet.display.v1`.
- [x] `xallet.io/display-organizer` owns native display surface actions over
  persistent local Package IPC, including capture, input, recording, and
  permission onboarding.
- [x] `xallet.io/shell-organizer` owns declared command health probes through
  `xallet.shell.v1`; its reusable `xallet.io/shell-probe` driver owns command
  execution and native output inside the Organizer Package.
- [x] `xallet.io/script-runner` owns approved load-plan shell execution as a
  Worker action; xalletd retains only task planning and lifecycle projection.
- [x] `xallet.io/process-runner` owns long-running native process Workers over
  persistent Package IPC; xalletd retains desired state, authorization,
  restart policy, quarantine, and Worker projection.
- [x] `xallet.io/webview-organizer` owns CDP and page-scene webview sessions
  over persistent Package IPC; xalletd retains session identity and the
  normalized interaction boundary.
- [x] `xallet.io/filesystem-observer` owns host and OCI directory usage probes
  through `xallet.filesystem.v1`; direct platform probing remains only an
  unconfigured development fallback.
- [x] `xallet.io/network-observer` owns declared HTTP health probes through
  `xallet.network.v1`; direct HTTP probing remains only an unconfigured
  development fallback.
- [x] The Webview development fallback uses the public
  `webview-organizer.AttachController` facade; xalletd no longer imports the
  Organizer's private CDP or page-scene implementation packages.
- [x] Worker Packages emit typed `xallet.worker.event.v1` lifecycle and task
  facts in `Result.Events`; xalletd attaches Entity/Node placement,
  deduplicates and persists them, while kernel control-event policy exposes
  only bounded neutral lifecycle fields and strips messages and arbitrary
  Worker payloads before subscriptions or Node synchronization.
- [x] Worker Package actions pass through kernel execution admission: the
  requested Worker operation resolves to the selected Package and Node,
  authorization is rebound to that selection, and the safe resolution trail
  is audited before invocation.
- [x] When an explicit composition has published its Computer graph, local
  Worker actions rebind the kernel candidate to the selected Worker Package
  record and its `worker.<operation>` capability; development startup may
  still use the descriptor candidate until the first inventory is available.
- [x] The desktop Main peer home renders the public Computer graph as Packages
  by role, live Workers, Containers, and observed relationships instead of
  reducing the Computer to provider-specific counts.
- [x] The development `xpost` workflow is scoped under the Worker components
  directory and consumes only the provider-neutral Webview Controller; its
  command is limited to flag parsing, Package attachment, and artifact I/O.
- [x] The standalone display stream gateway is scoped under
  `pkg/backend/interfaces/vncgateway`; `cmd/xallet-vnc-gateway` only reads
  configuration and starts its public interface handler.
- [x] Shared provider command execution and observation normalization live in
  the deliberately named `github.com/xallet/xallet/sdk/provideradapter` SDK; provider
  Organizers retain their own command mappings and identity.
- [x] The platform-specific filesystem usage probe lives in the public
  `github.com/xallet/xallet/sdk/filesystemprobe` SDK; the runtime no longer imports the
  Filesystem Observer Package implementation for its development fallback.
- [x] The platform-specific installer discovery and package-list parser lives
  in the public `github.com/xallet/xallet/sdk/installerprobe` SDK; both the Installer Observer
  Manager Package and xalletd's unconfigured fallback consume its normalized
  observations. The same SDK now owns native installer action construction for
  the Installer Manager Package and the runtime's development adapter. Its
  catalog now observes language package-manager Managers (npm, pnpm, Yarn, pip,
  Cargo, RubyGems, and Composer) alongside operating-system installers, with
  explicit Manager role/source metadata and platform-safe binary alternatives.
- [x] The native Builder executable lookup and version probe lives in the
  public `github.com/xallet/xallet/sdk/toolchainprobe` SDK; the Toolchain Observer Builder
  Package and xalletd's unconfigured fallback consume its normalized
  observations.
- [x] Generic application candidate and path probing lives in the public
  `github.com/xallet/xallet/sdk/packageprobe` SDK; the Package Observer Organizer consumes
  registry-declared identities and emits normalized observations, including
  related Packages and their declared relationships. xalletd has no
  software-family fallback or catalog.
- [x] The platform-specific virtualizer candidate and version probe lives in
  the public `github.com/xallet/xallet/sdk/virtualizerprobe` SDK; the Virtualizer Observer
  Organizer Package and xalletd's unconfigured fallback consume its normalized
  observations.
- [x] The bounded process-count probe lives in the public
  `github.com/xallet/xallet/sdk/processprobe` SDK; the Process Observer Organizer Package and
  xalletd's unconfigured fallback consume its normalized result without raw
  process listings.
- [x] The platform-specific display endpoint, native-session, container, and
  recording-readiness probe lives in the public `github.com/xallet/xallet/sdk/displayprobe` SDK;
  the Display Observer Organizer Package and xalletd's unconfigured fallback
  consume its normalized observation without local socket paths or desktop
  session details.
- [x] The bounded HTTP health probe lives in the public
  `github.com/xallet/xallet/sdk/networkprobe` SDK; the Network Observer Organizer Package and
  xalletd's unconfigured fallback consume only normalized status, latency, and
  generic messages without response bodies.
- [x] OCI engine health and capability parsing lives in the public
  `github.com/xallet/xallet/sdk/ociprobe` SDK; the OCI Manager Package and xalletd's
  unconfigured fallback consume normalized engine facts without native output,
  socket addresses, or host paths.
- [x] OCI lifecycle command construction and typed response projection live in
  the public `github.com/xallet/xallet/sdk/ociruntime` SDK; the OCI Manager Package and
  xalletd's explicitly unconfigured fallback use the same provider adapter,
  while Container identity and authorization remain in the kernel.
- [x] Bounded command health probing lives in the public
  `github.com/xallet/xallet/sdk/shellprobe` SDK; the Shell Organizer Package and xalletd's
  unconfigured fallback consume only typed health results without command
  output or environment values. The Package selects the reusable
  `xallet.io/shell-probe` driver and validates its typed `maxArgs` config at
  startup.
- [x] Placement-safe Computer environment probing lives in the public
  `github.com/xallet/xallet/sdk/computerprobe` SDK; the Computer Observer Organizer Package and
  xalletd's unconfigured fallback consume aggregate facts without interface
  names, addresses, host paths, or process details.
- [x] `npm run build:packages` produces every unique driver referenced by the
  registry Package manifests at the executable paths they declare, including
  cross-platform target selection.
- [x] Supervisor shutdown stops lifecycle-managed Package processes and lets
  persistent Package IPC servers remove their endpoints before `xalletd`
  exits; the Display Organizer entrypoint now participates in signal-aware
  shutdown as well.

## Phase 1 — Define the composable Package contract

- [x] Define the Package manifest with stable ID, version, publisher, roles,
  capabilities, requirements, entrypoint, platform support, and permissions.
- [x] Define role values: `organizer`, `manager`, `builder`, and `worker`.
- [x] Define Package requirements in terms of capabilities rather than vendor
  names such as Docker, Python, or Chrome.
- [x] Define the distinction between an installed Package, a live Worker, and
  a Manager-created Container.
- [x] Define Package relationships: `provides`, `requires`, `hosts`,
  `creates`, `contains`, `observes`, and `uses`.
- [x] Add schema validation and examples under `infra/registry/schemas` and
  `infra/registry/services`.
- [x] Add graph tests proving role classification and relationship traversal.

**Acceptance:** a Package manifest can describe an Organizer, Manager,
Builder, Worker, or a multi-role Package without embedding provider-specific
implementation in `xalletd`.

## Phase 2 — Make the plugin protocol the backend composition boundary

- [x] Use `xallet.plugin.v1` as the standard process boundary for backend
  Packages.
- [x] Support handshake descriptors declaring roles, capabilities, protocol
  version, supported operations, and platform support.
- [x] Separate plugin surfaces into observation, action, reconciliation,
  interface, event source, event consumer, storage, and transport.
- [x] Add request-scoped Package, Worker, Container, Node, and approval
  identity to plugin calls.
- [x] Add namespaced state operations so plugins cannot write directly to the
  kernel database.
- [x] Add capability-scoped secret references; credentials must remain outside
  normal plugin requests and responses.
- [x] Add plugin health, readiness, shutdown, restart, and failure reporting.
- [x] Keep stdin/stdout for simple plugins and add a persistent local socket
  transport for long-running plugins.
- [x] Let the Package host launch, supervise, health-check, and stop
  `transport: ipc` Packages through their local Unix-socket or Windows named
  pipe endpoint.
- [x] Add protocol tests for handshake rejection, capability enforcement,
  malformed responses, timeout, crash, restart, and version negotiation.

**Acceptance:** a plugin can be installed, started, queried, stopped, and
removed without recompiling or modifying the kernel.

## Phase 2A — Enforce process and directory isolation

- [x] Create the top-level `pkg/backend/kernel`, `pkg/backend/protocol`,
  `pkg/backend/transport`, `pkg/backend/components`, and `pkg/backend/interfaces` scopes.
- [x] Move or extract neutral domain contracts from `pkg/backend/internal/runtime`
  into `pkg/backend/kernel` and `pkg/backend/protocol`.
- [x] Define the local IPC transport used by long-running Packages with Unix
  domain sockets on Unix.
- [x] Add the equivalent named-pipe transport on Windows with a user-scoped
  security descriptor.
- [x] Define authenticated RPC for Packages placed on another trusted Node
  using mutual TLS and certificate-bound Xallet Node IDs.
- [x] Give every message a protocol version, request ID, Package ID, Node ID,
  operation, deadline, capability context, and structured error.
- [x] Preserve the transport context inside standalone Package handlers;
  observer, installer, shell, and virtualizer Packages now carry IPC
  cancellation and deadlines into their native probes or actions.
- [x] Move the interaction-engine provider HTTP mechanics into the public
  `github.com/xallet/xallet/sdk/interactionengine` boundary; keep xalletd's runtime adapter
  limited to fallback selection and conversion to internal display types.
- [x] Move host-local XSI directory mechanics into the public
  `github.com/xallet/xallet/sdk/filesystemvolume` boundary; keep volume identity, lifecycle,
  labels, and authorization in the kernel.
- [x] Add `xallet.io/filesystem-organizer` as the scoped Organizer Package for
  host-local volume creation/removal over `xallet.filesystem.v1`; explicit
  compositions fail closed when it is absent, while direct SDK mechanics are
  retained only for unconfigured development and tests.
- [x] Move transferable volume snapshot archive, restore, traversal checks,
  and digest mechanics into the public `github.com/xallet/xallet/sdk/volumearchive` boundary;
  keep snapshot identity, retention, authorization, and transfer policy in the
  kernel.
- [x] Route host/OCI directory disk creation and deletion through the local
  XSI provider and constrain deletion to the exact managed disk directory.
- [x] Require all Package state changes and observations to cross the wire;
  prohibit direct database access from Package projects.
- [x] Add process supervision, restart, health, readiness, and shutdown to the
  Package host.
- [x] Add contract tests that run the same Package against an in-memory test
  transport, local IPC transport, and authenticated RPC transport.
- [x] Add dependency checks or CI rules preventing Package-to-Package private
  imports and `kernel` imports from provider directories.

**Acceptance:** deleting or rebuilding one Package project does not require
recompiling unrelated Packages, and a Package can communicate with the kernel
only through the versioned IPC/RPC contract.

## Phase 3 — Extract backend capabilities into Packages

- [x] Make the HTTP API an Interface Package attached to the kernel.
- [x] Make ACP an Interface Package. Its protocol handler and descriptor live
  under `pkg/backend/interfaces/acp`; `pkg/backend/cmd/xallet-package-acp` only selects
  plugin, bridge, or router startup. The `interface` invocation kind is a
  boundary kind, while ACP remains a Worker Package rather than being
  mislabeled as a Manager.
- [x] Move remaining network integrations into Organizer
  Packages. Shell, virtualizer observation, lifecycle actions, VM disk
  mechanics, filesystem usage, host process observation, display readiness observation, and native
  display actions, and CDP/page-scene webview sessions are extracted; local QEMU and Apple Virtualization.framework
  machine start/stop/status now use the persistent Virtualizer Organizer;
  Cloudflare, Kubernetes, Terraform, and Vercel provider command mappings are
  now scoped under Organizer components; display-permission onboarding and
  native display action mechanics are shared through the public Permission
  Probe and Display Action SDKs; the Network Observer and command-backed
  provider Organizers now serve their versioned contract through persistent
  local IPC when selected, so provider commands remain inside the Organizer
  Package while receiving kernel-owned cancellation and deadlines; drive-backed
  disk mount mechanics now use the persistent `xallet.io/drive-mounter`
  Organizer Package and `xallet.drive.v1`; host-local volume creation and
  removal now use the persistent `xallet.io/filesystem-organizer` Package and
  `xallet.filesystem.v1`; signed outbound HTTP delivery now crosses the
  persistent `xallet.io/http-delivery` event-consumer Worker with an exact
  Host Broker network permit; VM guest TCP health now crosses the selected
  Network Observer Organizer with the same exact permit rather than dialing
  from the runtime; Pocket application ingress now crosses the persistent
  `xallet.io/application-gateway` Organizer using `xallet.gateway.v1`, with a
  prepare/activate lifecycle and renewable exact Host Broker listener and
  loopback-upstream permits; an explicit composition without that Organizer
  fails routed Pocket startup instead of opening listeners in xalletd; the
  local peer-route proxy now crosses the persistent
  `xallet.io/peer-route-gateway` Organizer using `xallet.peer-route.v1`; its
  generated credential uses one-time secret delivery, and its digest-only
  host facade returns route-scoped signatures and exact outbound permits
  without exposing Node keys; OCI display-provider TCP readiness now also
  crosses the selected Network Observer with Pocket/Item scope and an exact
  Host Broker permit. The direct network paths left in `internal/runtime` are
  limited to core Interface/RPC/registry transport and explicitly
  unconfigured development fallbacks, not composed provider integrations.
  - [x] Extract local Pocket application ingress to the persistent
    `xallet.io/application-gateway` Organizer Package. Its
    `xallet.gateway.v1` prepare/activate contract returns bounded allocated
    ports to the kernel, and every listener or upstream network effect remains
    gated by an exact short-lived Host Broker permit.
  - [x] Extract the local peer-route proxy into the persistent
    `xallet.io/peer-route-gateway` Organizer Package. Its private
    `xallet.peer-route-facade.v1` callback carries only a request digest and
    receives a route-scoped signature plus an exact Host Broker connect
    permit. `NetworkScopePeerRoute` protects its listener independently from
    application ingress, while Node private keys, trust, replay admission,
    route leases, and route authorization remain kernel-owned.
  - [x] Route OCI display-provider readiness through the selected Network
    Observer Organizer. Explicit compositions fail immediately when it is
    absent; the request carries the Pocket, engine-provider Item, provider
    Load identity, and one exact `host.network.connect` permit.
- [x] Keep extracted action-capable provider Organizers on a persistent local
  Package boundary. Network health observation and Cloudflare, Kubernetes,
  Terraform, and Vercel command-backed Organizers now expose IPC server
  entrypoints, and drive-backed disk mounting now runs through the persistent
  Drive Mounter Organizer; the kernel retains command intent, deadlines, and
  provider-neutral results.
- [x] Move browser, installer, package-manager, and container-engine support
  into Manager Packages. Browser observation has been extracted first;
  browser observation now emits its bundled Builder Package facts through the
  Manager boundary, and installer observation is now extracted; installer action and
  container Manager behavior are now extracted through
  `xallet.io/installer-manager` and `xallet.io/oci-manager`. Browser context
  execution is now explicitly a Link-peer boundary; the shared native browser
  and installer probes are now outside xalletd. All installerprobe package
  manager providers now have independently selectable Manager Packages, while
  the generic Installer Manager remains an explicit fallback. OCI command
  mechanics are shared through the public
  `github.com/xallet/xallet/sdk/ociruntime` adapter and the executable OCI Manager is accepted
  over persistent IPC for handshake, health, endpoint ownership, and shutdown;
  devcontainer OCI feature metadata and install scripts are read through the
  selected Manager's typed Container operator rather than a host `docker cp`
  command; physical Container-engine execution remains environment-dependent.
- [x] Move all interpreters, compilers, runtimes, and execution engines into
  Builder Packages. The initial toolchain observer extraction is complete;
  service-declared Builder candidates now use `xallet.builder.v1`; Worker
  execution now admits declared `runtime.*` and `build.*` requirements against
  observed Builder Packages, binds the selected `builderPackageId` into the
  Worker kernel resolution and IPC/RPC request, persists that identity on the
  live Worker state, kernel Load observation, and V1/Computer graph, and
  projects the selected Builder→Worker `hosts` relationship. The Toolchain
  Builder now emits explicit role/source metadata, while scoped Builder
  Packages own the family defaults for the supported interpreter, runtime,
  compiler, and language-toolchain candidates. The generic observer accepts
  only explicit candidates; the SDK candidate set remains available only to
  the unconfigured xalletd development fallback.
- [x] Represent active application/service/automation work as Worker Packages
  and live Worker instances. Managed process and Container projections already
  produce live Worker instances; the approved local-script Worker action now
  runs through its own Package executable and protocol boundary.
- [x] Keep Containers as Manager-created isolation boundaries containing
  Workers, not as a Package role. The OCI Manager action contract now owns
  Container lifecycle, network and volume attachment, operator calls, and
  engine inventory while the kernel keeps Container and Worker identity. The
  stable Xallet Container ID now crosses the typed Manager boundary separately
  from the provider-native instance ID and is preserved on lifecycle and
  observation calls. An explicit composition exposes no built-in native
  Container adapter when the OCI Manager Package is absent.
- [x] Replace direct kernel imports of provider implementations with capability
  requests resolved through the Package graph. `internal/runtime` now imports
  only public protocols and SDKs; the unconfigured Webview fallback is
  registered by `cmd/xalletd` startup wiring, while composed Webview actions
  continue through the selected Organizer Package.
- [x] Bind selected Package adapters only after capability/role resolution;
  the Supervisor no longer activates the first matching manifest in a
  composition.
- [x] Give every extracted Package family a scoped implementation, manifest,
  tests, and protocol client/server implementation. Declarative Package
  manifests may share a driver executable; `xallet-package-boundary-check`
  verifies that every manifest points to a driver command, that the command
  imports the matching scoped implementation, and that the implementation has
  tests. All registry drivers expose the versioned Package protocol; ACP keeps
  its documented stdio transport while the other registry Packages support
  persistent local IPC.

**Acceptance:** removing a Docker, browser, display, or cloud Package removes
only its capabilities; the kernel still starts, serves the remaining
interfaces, and reports the missing capability clearly.

## Phase 4 — Add composition profiles

- [x] Define a `RuntimeComposition` manifest for selecting installed Packages.
- [x] Support minimal, desktop, guest, server, and development compositions.
- [x] Resolve Package dependencies before startup.
- [x] Reject unsatisfied, conflicting, untrusted, or platform-incompatible
  compositions with actionable diagnostics. Platform selection, declared
  Package conflicts, and untrusted Package rejection are enforced; trusted
  Package manifests can additionally be required to carry a verified Ed25519
  registry signature through the host trust policy.
- [x] Record the active composition and Package versions in Computer
  inventory.
- [x] Allow Packages to be enabled, disabled, upgraded, downgraded, and
  removed through the audited `composition.apply` operation at
  `PUT /api/registry/composition`. The desired composition is revisioned and
  persisted independently from runtime Load state.
- [x] Reconcile composition changes without losing Entity or Worker identity.
  A removed or replaced Worker Package receives a stop request first; affected
  Workers retain their manifest, Worker ID, desired state, logs, and state
  history. Removed Packages quarantine those Workers, while a reselected
  Package clears that Package-unavailable quarantine for normal reconciliation.
  Activation manifests are preflight-validated before the current composition
  is stopped, so an invalid transport or Package declaration leaves the
  current runtime serving.
  Legacy provider-specific virtualizer components are also resolved only from
  active Organizer manifests, so a stopped registry instance cannot become a
  hidden execution path. Direct Worker execution, Worker handoff admission,
  and external storage readiness use the same active-manifest authority.

Example:

```yaml
apiVersion: xallet.io/v1
kind: RuntimeComposition
packages:
  - xallet-api-v1
  - xallet.organizer.shell
  - xallet.manager.browser
  - xallet.manager.container
  - xallet.builder.node
```

**Acceptance:** the same kernel can boot with different capability sets based
on a composition profile.

## Phase 5 — Move discovery and observation out of the kernel

- [x] Define the normalized Package observation contract and carry it through
  `xallet.plugin.v1`, including Worker observations; Container and event
  observation shapes remain.
- [x] Keep arbitrary host process discovery privacy-safe and aggregate.
- [x] Allow trusted observation Packages to publish detailed records only when
  the user has granted the relevant capability. Grants are control-plane
  records at `/api/registry/observation-grants`; without one, trusted Packages
  publish only Package summaries.
- [x] Normalize observations into the Computer graph through the kernel.
- [x] Attach every observation to its source Package, Node, and observation
  timestamp. The public Computer software graph now exposes
  `observedByPackageId` and `observedAt` for Packages, Workers, Containers,
  installations, and relationships.
- [x] Store external or untrusted observations separately from Xallet-managed
  Workers and Containers. They are retained in
  `external_runtime_observations` and do not participate in placement or
  capability resolution.
- [x] Ensure observation failure degrades one Package rather than taking down
  the backend. Each observer remains best-effort and the final graph ingress
  applies per-Package policy before validation.
- [x] Route host process observation through the selected Organizer Package;
  when no explicit composition is configured, the in-process aggregate probe
  remains only as a development fallback.
- [x] Route host display readiness observation through the selected Organizer
  Package; when no explicit composition is configured, the in-process probe
  remains only as a development fallback.
- [x] Route native display surface actions through the selected persistent
  Organizer Package; explicit compositions without that Package report native
  display actions as unavailable.
- [x] Route Computer environment observation through the selected Computer
  Observer Organizer Package; the direct CPU, memory, network, and
  containerization probe remains only for an unconfigured development runtime.
- [x] Route interaction-engine provider discovery, connection, observation,
  calls, events, disconnect, and WebRTC signaling through the selected
  persistent Interaction Engine Organizer Package over IPC. The direct
  provider client remains only as an unconfigured development fallback.
- [x] Add a bounded control-event cursor subscription. Interfaces and Link
  peers can wait on `/api/sync/events?after=...&waitMs=...` while receiving the
  same durable, normalized event batches used by ordinary cursor polling.

**Acceptance:** Xallet can answer what is installed, what is running, what
capabilities exist, and which Package supplied each observation.

## Phase 6 — Move reconciliation and execution out of the kernel

- [x] Make the kernel resolve intent to capabilities and select eligible Nodes.
  Worker Package operation admission now uses the neutral kernel resolver;
  ordinary OCI Load placement now resolves `container.create` across eligible
  Computer Nodes through the same resolver; guest OCI placement now uses the
  same single-candidate resolution after the guest binding is validated. Direct
  Worker Load placement now resolves the requested Worker Package's
  `worker.apply` capability across eligible Computer Nodes, preflights each
  declared Builder requirement on the candidate Computer, and retains the
  selected Builder in the resolution trail; it persists the selected
  Package/Node pair; cross-Computer activation uses the signed remote command
  path; the restart handoff acceptance now exercises the
  prepare/activate flow through a real local TLS HTTP boundary.
  Local Package activation now also resolves capability plus declared role
  through the same kernel selection boundary before binding an adapter.
- [x] Move Remote Load, Worker-handoff, and replication control calls onto the
  versioned authenticated Node-control RPC transport.
  `xallet.node-control.v1` now carries Remote Load desired-state, execution,
  and log requests; signed replication pull and batch exchange; and the
  prepare/activate/cancel handoff flow. Pairing creates and retains the public
  mTLS certificate tied to each protected Node key; xalletd publishes a pinned
  `runtime.node.control.rpc` endpoint. The signed command or replication
  payload remains the durable authorization layer, while a selected RPC
  endpoint fails closed rather than changing transport.
- [x] Move the remaining trusted-Node control paths onto Node-control RPC.
  Guest enrollment bootstraps pin the parent certificate and permit a fresh
  guest certificate only for its one-time claim; the first inventory report
  then uses the newly trusted channel. Target Computer snapshot
  import/restore attestations now use `volume-snapshot-handoff.attest` over
  the same pinned mTLS transport. The signed HTTP routes remain only as a
  development fallback for a Node that has not published Node-control RPC.
- [x] Route local Pocket planning through observed Manager Package candidates.
  Runtime eligibility still filters engine health and workload requirements;
  the kernel selects `container.create` for each Item and the derived plan
  retains the safe Package/Node resolution trail.
- [x] Route distributed Pocket container foundations through the same local
  Package/Node planner before a signed remote placement is accepted; the
  receiving Computer still does not choose a peer or alter the durable
  placement record.
- [x] Resolve Pocket Builder requirements through the kernel. Version and
  capability filtering remains an observation eligibility check; the selected
  Builder Package and Computer Node are resolved and retained in the use state.
- [x] Let Organizer Packages plan and request approved environment changes
  through the typed `Result.Plan` contract. xalletd validates and persists the
  safe plan projection, then gates `apply` and `remove` on the kernel approval
  record before invoking the selected Organizer Package.
- [x] Let the `xallet.io/oci-manager` Manager Package create, start, stop,
  remove, log, inspect, attach networks and volumes, execute operator calls,
  authenticate registries, enumerate OCI resources, and probe engine health
  through `xallet.oci.v1`; explicit compositions do not use a direct kernel
  engine probe or native Container execution fallback.
- [x] Let the `xallet.io/installer-manager` Manager Package verify, install,
  remove, upgrade, list host packages, and discover Builder recipes through
  `xallet.installer.v1`.
- [x] Keep provider-specific context and command execution in the selected
  Link Package through `xallet.link.v1`; keep only authorization, durable
  command state, and signed routing in the kernel.
- [x] Admit browser-use context binding through the kernel. Runtime context
  eligibility remains local to the Computer observation, while the selected
  Manager Package and Computer Node are resolved and audited before the Link
  binding enters its approval state.
- [x] Route declared command health probes through the selected Shell Organizer
  Package; the in-process command runner is only a development fallback when
  no explicit composition is configured.
- [x] Extract broader package-manager providers and remaining host provider
  actions out of the kernel runtime. Host-load verification and Builder
  installation now route through the selected Installer Manager Package,
  including task-level binary detection, display-encoder verification, and
  typed Builder installation-recipe discovery;
  display permission onboarding now routes through the selected Display
  Organizer Package;
  unconfigured development runtimes retain only the bounded native fallback
  through the public Installer Probe SDK. Installer command construction is no
  longer duplicated in xalletd. OCI lifecycle command construction now uses
  the public OCI Runtime SDK in both the Manager Package and the explicit
  development fallback. Declared virtualizer lifecycle actions
  now use `xallet.io/virtualizer-organizer`, including one-shot external VM
  actions, typed VM disk/snapshot operations, and persistent local machine
  actions; shared native display-permission mappings now live in the public
  Permission Probe SDK; the in-process path remains only for development
  compositions that do not select the Organizer Package. The public Installer
  Probe SDK and Installer Manager now cover MacPorts, Snap, Flatpak, Nix, APK,
  Scoop, and WinGet listing/action paths in addition to Homebrew, APT, DNF,
  Pacman, and Chocolatey; language package-manager Managers are also
  observable/actionable through the same boundary. A scoped capability such as
  `package.install.action.npm` may now select an independent Manager Package
  for one provider while the unscoped capability remains the general fallback;
  all installerprobe package-manager candidates now have scoped Manager
  Packages, and Nix inventory uses JSON profile output while discarding
  host-private store paths.
- [x] Prove scoped Manager composition with the standalone Homebrew, npm, APT,
  WinGet, pip, Cargo, pnpm, Yarn, RubyGems, Composer, MacPorts, Chocolatey,
  Scoop, DNF, Pacman, Snap, Flatpak, Nix, and APK Manager Packages in the
  development registry. Each reuses the public Installer Probe SDK and typed
  installer protocol while remaining a separately supervised IPC process;
  composition selection determines which provider Packages are active.
- [x] Add the declarative `package-install` runner. Builder provisioning can
  now select the existing Installer Manager Package by implementation, verify
  the target Package, and issue a typed install request without creating a new
  executable or embedding a native package-manager command in xalletd. Custom
  preparation remains available through the explicitly approved
  `scripted-load` runner.
- [x] Let the Toolchain Builder Package expose executable requirements and
  health, including service-declared candidates through `xallet.builder.v1`.
- [x] Let Worker Packages perform user or service work and emit events. The
  process and script Worker Packages now emit typed lifecycle/completion facts
  through `xallet.worker.event.v1`; xalletd persists them as `WORKER_EVENT`
  control events while keeping output and host-private details out of the
  event stream.
- [x] Keep approval, audit, and final desired/observed state in the kernel.
  Approval and audit remain kernel stores, while local Worker lifecycle state
  now persists through `LoadStateStore` and host/replicated observations use
  `LoadObservationStore`; Package-private diagnostics stay outside both
  neutral final-state projections.
- [x] Bind Worker actions to a kernel-owned authorization context before the
  Package boundary. Durable approval records and audit persistence remain
  kernel responsibilities; process and in-process Workers now receive the
  same structured decision context.
- [x] Apply the same kernel execution-admission gate to selected Package
  adapters. Manager and Organizer operations now resolve the concrete
  Package/Node capability and receive a bound authorization context before
  crossing IPC/RPC; adapter code remains protocol translation only.
- [x] Keep Organizer plan/change identity at the Package boundary. Plans carry
  only bounded IDs, actions, resource labels, and safe summaries; approval,
  desired/observed state, and audit remain kernel-owned.
- [x] Route approved load-plan shell tasks through the selected Script Worker
  Package; the in-process adapter is only a development fallback when no
  explicit composition is configured. Devcontainer initialize and shutdown
  commands use the same Worker boundary when the Script Worker is selected.
- [x] Route long-running native process Loads through the selected persistent
  Process Worker Package; the direct host process supervisor remains only a
  development fallback when no explicit composition is configured.
- [x] Disable direct long-running process and in-process virtualizer managers
  when an explicit composition omits their Worker or Organizer Package; those
  paths remain development fallbacks only.
- [x] Add bounded retry, quarantine, and failure policy at the Worker lifecycle
  boundary. The host preserves desired state, schedules exponential backoff,
  and records a safe quarantine reason after the retry limit.
- [x] Define the `xallet.worker.handoff.v1` contract and kernel admission plan:
  stateless restart handoff is opt-in, stateful handoff requires checkpoint
  support, and no process, path, credential, or provider payload crosses the
  boundary.
- [x] Implement signed Worker handoff RPC and source/target reconciliation.
  The source and target share a durable handoff record and idempotency key;
  signed prepare and activation messages carry only portable Pocket intent,
  and the target recreates the Worker through the normal Package lifecycle
  with a kernel-issued authorization context.
- [x] Add signed target-aware cancellation and resume handling for recovery:
  prepared targets can be cancelled through the signed boundary, while a
  source-stopped handoff can retry activation without recreating the source.
- [x] Implement portable checkpoint transfer for stateful Worker handoffs.
  The source Worker Package exports a bounded, identity-bound JSON checkpoint;
  the signed handoff persists and digest-checks it, and the target Worker
  Package imports it before `apply`. Checkpoint handoff remains explicitly
  opt-in through the kernel policy; live process or host-volume migration is
  outside this contract.
- [x] Add resolution trails showing Package, capability, Node, Manager,
  Builder, Container, and Worker decisions. The neutral kernel resolver now
  records these safe identities and the capability explanation API projects
  the trail; observed Worker and Container links are included when present.
- [x] Route ordinary OCI Load placement through kernel capability resolution.
  Resource, trust, freshness, engine-contract, and local Core checks remain
  runtime eligibility filters; the kernel selects the eligible Manager/Builder
  Package and Computer Node and the assessment API returns its safe trail.
- [x] Extend durable Load placement and signed remote activation to direct
  Worker Packages. Worker placements persist `PackageID` instead of inventing
  an OCI `EngineID`; target admission verifies the observed Worker Package and
  recreates the Load through the normal Worker lifecycle.

**Acceptance:** a Pocket can run the same Worker intent through different
Managers and Builders without changing its portable declaration.

## Phase 7 — Client and API composition

- [x] Expose Package roles, capabilities, Workers, Containers, and graph
  relationships through the public API. `/v1/computers/{id}` now returns the
  composed software graph, and `/v1/composition` returns the safe active
  Package composition projection.
- [x] Add an explanation endpoint for “why is this capability available,
  blocked, or asking for approval?” `GET /v1/capabilities/explain?id=...`
  returns the capability plus safe composition, Computer-observation reasons,
  and a Package/Node execution resolution trail.
- [x] Make desktop views render the composed graph rather than hard-coded
  provider categories. The Main peer home consumes `/v1/computers/{id}` and
  renders Package roles, live Workers, Containers, and graph relationships.
- [x] Make browser and mobile clients consume only the capabilities exposed by
  their installed Link Packages. Browser commands are derived from the shared
  Link capability descriptor, and mobile pairing advertises its shared Link
  capability set.
- [x] Make display-control HTTP routes independently selectable as an
  Interface Package. The display route group crosses the public HTTP facade
  and can be omitted without mounting the legacy `/api/display/*` surface.
- [x] Make Link command routes independently selectable as an Interface
  Package. The Link route group crosses the public HTTP facade and can be
  omitted without mounting `/api/link/commands/*`.
- [x] Make registry and composition HTTP routes independently selectable as an
  Interface Package. The registry route group crosses the public HTTP facade
  and can be omitted without mounting `/api/registry/*`.
- [x] Make Entity control-plane HTTP routes independently selectable as an
  Interface Package. Identity, node membership, account, routing, event,
  pairing, ingress, and replication routes cross the public HTTP facade and
  can be omitted without mounting those `/api/*` surfaces.
- [x] Make runtime/workload HTTP routes independently selectable as an
  Interface Package. Inventory, placement, Pocket, Load, Worker handoff, and
  engine routes cross the public HTTP facade and can be omitted without
  mounting those `/api/*` surfaces.
- [x] Make storage HTTP routes independently selectable as an Interface
  Package. Managed volume, virtual disk, and provider drive routes cross the
  public HTTP facade and can be omitted without mounting those `/api/*`
  surfaces.
- [x] Keep V1 interface-specific APIs outside the kernel data model. The VNC
  gateway has been extracted to `pkg/backend/interfaces`, and the public V1
  response projections plus OpenAPI document now live under
  `pkg/backend/interfaces/http`; runtime only adapts kernel and host records to
  those wire models. V1 Entity/Profile setup, recovery, security, and passkey
  routes now use the same public facade boundary. Legacy event ingestion and
  feed routes now use the same narrow EventSource facade.
- [x] Make display-control HTTP routes independently selectable as an Interface
  Package. Surfaces, captures, recordings, artifacts, viewers, signaling, and
  OCI display sessions now cross one typed display facade; the kernel retains
  native display mechanics and authorization.
- [x] Extract the remaining non-V1 interface route handlers and projections
  from `pkg/backend/internal/runtime` into their Interface Package projects. The
  route families are independently selectable and the stable read/control
  projections now use narrow sources under `pkg/backend/interfaces/http`. Core
  transport entrypoints remain intentionally kernel-owned: health/discovery,
  the peer gateway, the entity ingress proxy, and signed peer protocol
  callbacks.
  Pocket Item Link actions and Organizer approval/state, plus Load placement
  planning, storage movement, dispatch, failover, scaling, placement logs,
  Worker execution/handoff, and VM snapshot actions now use typed handlers.
  All listed product actions now use typed request/result contracts while
  approval, placement, reconciliation, and provider mechanics remain in the
  kernel or selected Package. The shipped `xallet.io/api-v1` external
  Interface Package now runs through supervised IPC and a private named
  facade-call contract; the built-in implementation remains the fallback when
  its artifact is unavailable.
- [x] Update OpenAPI, shared TypeScript types, schemas, and examples together
  for the Worker handoff contract and `/v1/worker-handoffs` projection.

**Acceptance:** clients can display the active composition and explain every
running Worker and capability without knowing which provider Package supplied
it.

## Verification checklist

- [x] `npm --workspace @xallet/runtime run compile`
- [x] `cd pkg/backend && go test ./internal/runtime ./cmd/xalletd` (full runtime
  suite and daemon package pass in the current environment)
- [x] `npm run build` (all 11 workspace build tasks completed; generated
  artifacts are cleaned after verification)
- [x] Start a minimal composition with no container or browser Packages. The
  executable-backed smoke starts the kernel-only profile and creates no Package
  IPC endpoint.
- [x] Start a desktop composition with browser and display Packages. The
  executable-backed smoke launches the built registry Packages, observes the
  persistent IPC endpoints, and confirms all endpoints are removed on shutdown.
- [x] Run a Worker directly on a Computer. `TestExecutableWorkerPackageRunsDirectlyOnComputer`
  launches the registry Script Worker binary over persistent local IPC, runs an
  approved one-shot action, checks the kernel-owned Worker state and Package
  health, and verifies the IPC endpoint is removed during shutdown.
- [x] Launch the executable OCI Manager Package over persistent local IPC.
  `TestExecutableOCIManagerPackageUsesPersistentIPC` checks the real Manager
  binary's handshake and health response, confirms kernel-owned endpoint
  creation, and verifies the endpoint is removed on shutdown without requiring
  a local Container engine.
- [x] Launch the executable Drive Mounter Organizer over persistent local IPC.
  `TestExecutableDriveMounterPackageUsesPersistentIPC` checks the real
  Organizer binary's handshake and health response, confirms kernel-owned
  endpoint creation, and verifies endpoint cleanup without requiring rclone or
  a mounted filesystem.
- [x] Run a Worker inside a Manager-created Container. The selected OCI Manager
  contract test (`TestManagedWorkerRunsInsideContainerThroughSelectedManagerPackage`)
  covers kernel → Manager Package create/start/inspect/stop and Container
  identity without native fallback. The opt-in executable test
  (`TestExecutableOCIManagerRunsRealContainer`) now covers the physical
  Package → engine → Container path when `XALLET_TEST_OCI_IMAGE` points to an
  already-present image and a local Docker or Podman daemon is running. The
  existing physical acceptance test passes with the already-present
  `alpine:3.20` image through Docker provided by OrbStack; it creates,
  inspects, and stops the Manager-created Container without native fallback.
- [x] Remove a Manager Package and verify the kernel remains healthy.
  `TestRemovingManagerPackageKeepsKernelHealthy` removes the selected Manager
  and confirms the `/healthz` kernel endpoint remains healthy.
- [x] Stop a plugin and verify its Workers are quarantined and audited.
  `StopPlugin` now stops matching Workers before stopping the Package, retains
  their desired-running state in quarantine, records safe `PACKAGE_STOPPED`
  and `PACKAGE_STARTED` audit entries, and resumes the intent on start.
- [x] Confirm secrets, host paths, process arguments, and provider-native
  payloads do not leak into the public graph. Computer projections omit host
  paths, command arguments, secret references, process IDs, and provider error
  text; `TestComputerGraphDoesNotExposeHostPrivateWorkerDetails` verifies the
  persisted node detail boundary. Provider-backed control APIs retain only
  explicitly authorized management records outside the graph projection.
- [x] Confirm the product vocabulary contains no generic `Layer` concept;
  software is modeled as Packages with Organizer, Manager, Builder, and Worker
  roles, while Container is an isolation boundary managed by a Manager.
- [x] Build the extracted Package and public SDK projects without kernel
  imports: `go test -run '^$' ./components/... ./sdk/... ./cmd/xallet-package-*`
  compiles the independent projects, and `xallet-package-boundary-check`
  enforces their import boundaries.
- [x] Build all registry Package drivers into the manifest paths with
  `npm run build:packages`; the cross-platform helper discovers unique
  executables from registry data without starting them.
- [x] Enforce registry Package artifact alignment with
  `xallet-package-boundary-check`: every plugin manifest maps to an existing
  driver command, the command imports one scoped implementation, and that
  implementation has tests. Multiple manifests may intentionally share a
  driver.
- [x] Run the Package contract over local IPC. The contract test also covers
  persistent Package IPC and state namespacing.
- [x] Run the same Package contract over authenticated RPC on a trusted Node;
  mutual TLS and certificate-bound Node IDs are tested in the same transport
  suite.
- [x] Verify Packages cannot open the kernel database or another Package's
  private state directly. The boundary checker covers Packages and public
  SDKs; the scoped database-migrator Worker remains the documented schema
  evolution exception.
- [x] Run an isolated headless `xalletd` without the desktop application. The
  daemon starts in `observe` mode, returns the provisional local Computer from
  `/v1/status` and `/v1/computers`, and its Computer detail reports real,
  privacy-safe Volume, Network, and Display Peripheral Packets from the
  selected Organizer Packages.

## Non-goals

- [ ] Do not turn the backend into a collection of independently deployed
  microservices before the local Package boundary is stable.
- [ ] Do not let plugins mutate kernel tables directly.
- [ ] Do not make provider names part of portable Pocket intent.
- [ ] Do not treat every observed process as a fully identified Worker.
- [ ] Do not make Containers a fifth Package role.
