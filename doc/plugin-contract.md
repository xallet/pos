# Package Plugin Contract

Status: development contract for `xallet.plugin.v1`.

An installed Package may expose one or more explicit surfaces. A request names
the surface being used, so the kernel can authorize the smallest boundary
needed for that operation:

| Surface | Responsibility |
| --- | --- |
| `observation` | report normalized Package, Worker, Container, health, or event facts |
| `action` | perform an approved change or lifecycle action |
| `reconciliation` | validate, plan, or update desired state |
| `interface` | expose an external client or agent protocol |
| `event-source` | produce normalized events for Xallet |
| `event-consumer` | receive authorized normalized events |
| `storage` | provide namespaced Package state through the kernel contract |
| `transport` | provide or bridge a communication channel |

The operation-to-surface mapping is:

```text
validate, plan, update → reconciliation
apply, remove          → action
observe, health        → observation
event.consume          → event-consumer
interface.http         → interface
```

Every message requires a request ID. Every non-handshake request can carry the
Package, Node, Worker, Container, approval, capability context, and deadline
that authorize the call. Secrets,
provider-native payloads, host paths, and database handles do not cross this
contract.

The descriptor, manifest schema, and handshake must agree on the declared
surfaces. A Package may declare several surfaces, but the process host checks
that each requested operation is advertised before invoking it.

Package manifests may select `transport: stdio` for one-request processes or
`transport: ipc` for a stateful local Package. IPC Packages receive the
`XALLET_PACKAGE_IPC_ENDPOINT` startup variable and serve newline-delimited
`xallet.plugin.v1` requests through the local Unix-socket or Windows named-pipe
transport. The host supervises their process and stops them during composition
changes.

An explicit composition also controls host execution fallbacks. Long-running
process Loads require a selected Worker Package, and local QEMU/VZ or
deploy-command virtualizer actions require the selected Virtualizer Organizer.
The in-process process supervisor and direct virtualizer adapters are retained
only for an unconfigured development runtime.

Outbound HTTP event delivery follows the same composition rule. The kernel
selects the target, filters and signs the envelope, owns retry/audit/durable
state, and invokes the selected `event.consume` Worker through IPC. The Worker
must validate the attached `host.network.connect` permit immediately before
connecting and must not return a provider response body. An explicit
composition without an `event.delivery.http` Worker fails closed; direct HTTP
delivery exists only for an unconfigured development runtime.

Package activation is capability- and role-based. xalletd asks the kernel
resolver for the requested capability and role, then binds only the selected
Package invoker; composition order is not provider authority. If no eligible
Package is resolved, the corresponding capability remains unavailable (or uses
the explicitly documented unconfigured development fallback).

Pocket Organizer Items follow the same rule. In an explicit composition,
`organizer.apply` or `organizer.remove` is resolved with the Organizer role
before a provider invoker is bound. A provider or component label only narrows
the candidate set; it is not itself execution authority.

Service runners use the same provider-neutral vocabulary: deployment behavior
is declared with `driver: deploy-command`, while `provider` and `component`
identify the selected Organizer Package. xalletd does not infer a deployment
driver from provider-specific names.

All host provisioning runner shapes also declare `implementation`, the
selected reusable Package that owns the mechanics. For example,
`driver: process` with `implementation: xallet.io/process-runner` sends the
declared command intent through the Process Worker Package; it does not ask
xalletd to start the command itself. `scripted-load`, `oci`, `devcontainer`,
and `virtual-machine` use the corresponding Script Worker, OCI Manager, and
Virtualizer Organizer Packages. `implementationVersion` can constrain the
selected Package version. A service's optional `package` field identifies its
target Package for installation or verification and is deliberately separate
from the implementation Package. For active Worker invocations that identity
is carried on the wire as `targetPackageId`; `packageId` remains the selected
implementation Package used for admission and transport identity. The
registry rejects a provisioning runner without an implementation, and an
explicit composition reports the Load as unavailable when that Package is not
selected.

`package-install` is the declarative reuse path for provisioning. Its
`implementation` names an Installer Manager Package. Either `package` names
the manager-native target, or `capability` asks that Manager to resolve the
target from its provider-neutral Builder catalogue. `binary` is an optional
post-install check and `binaries` is an ordered discovery list when platforms
use different executable names. `manager` optionally pins the native manager
route (or uses `host` for the Manager's default). The Package Installer
Organizer verifies before installing and sends typed `xallet.installer.v1`
requests to that selected Manager. It does not turn the registry entry into a
shell command or a standalone Load. Use `scripted-load` when an existing
Installer Manager cannot express the required preparation.

The same rule applies to observation. Builder, Manager, and Organizer
observers are selected from their advertised capability and role before an
observation request is created. A Package that is removed from an explicit
composition cannot be rediscovered through its old fixed identifier.

Ingress certificate and public-DNS provisioning uses the typed
`github.com/xallet/xallet/protocol/ingress` contract. `xalletd` sends only Entity ingress intent
through the normal `xallet.plugin.v1` action or reconciliation surface. DNS
and certificate Organizer Packages return normalized readiness and safe secret
references; ACME challenges, DNS credentials, private keys, and provider
request bodies remain inside the selected Package.

An explicit composition is also represented in the local Computer software
graph. Each selected Package is projected with its manifest roles, version,
provided capabilities, active status, and its own Package ID as provenance.
This lets placement and graph clients reason about selected Workers and
Managers using the same Package vocabulary as host observations.

For a selected Worker, the local action boundary uses that Computer-graph
Package as the kernel admission candidate when inventory is available. The
operation is resolved as `worker.<operation>` against the Package and local
Node before the Worker invocation crosses IPC/RPC. A development runtime may
temporarily use the handshake descriptor while its first inventory is being
published.

Provider Organizer Packages such as Cloudflare, Kubernetes, Terraform, and
Vercel keep command mappings and provider-specific normalization in their
scoped component project. Their executable entrypoint is only transport
wiring; the kernel sees the same versioned Package contract as any other
Organizer.

## Interface Packages

An Interface Package uses `interface` as its protocol invocation kind and
declares the `interface` surface. This kind is a boundary classification, not
a fifth Package role. The manifest still assigns the Package one or more of
the four product roles. For example, `xallet.io/acp` is a Worker Package that
exposes an ACP interface; its bridge, router, descriptor, and plugin handler
are scoped under `pkg/backend/interfaces/acp`, while its command project contains
only startup wiring.

An HTTP Interface Package may also run as a separately supervised process. Its
manifest declares `kinds: [interface]`, `surfaces: [interface]`, and a
`config.prefix` such as `/v1`. xalletd keeps the public HTTP listener and
authentication boundary, then forwards one bounded request at a time over the
`xallet.interface.v1` payload carried by the normal `xallet.plugin.v1` IPC
transport. The request includes method, path, query, safe headers, body, and
deadline; bearer tokens, cookies, and other transport credentials are removed
before crossing the Package boundary. The Package returns only a bounded
status, safe headers, and body. It never receives the kernel database, a
provider implementation, or a live host request object.

When the host requires authorization, every external HTTP route requires a
valid host bearer credential, including routes at custom prefixes. External
routes do not inherit the signed peer-transport exemptions from `/api`.
The `/v1` authentication and recovery endpoints retain their bootstrap flow;
their handlers validate the submitted authentication or recovery proof.
Built-in snapshot receipt and attestation callbacks are exempt from the
operator-token gate only under `/api/volumes/`; matching a callback-shaped
suffix elsewhere does not grant that exemption. The volume handlers still
verify the receiver's signed proof.

The runtime seam is opt-in so the built-in V1 and legacy Interfaces continue
to provide the default headless experience when no external artifact is
installed. A selected external Interface Package replaces the built-in route
at the same prefix and inherits the host's lifecycle, failure, CORS, approval,
audit, and authentication rules. The shipped `xallet.io/api-v1` Package is the
first external implementation: it uses typed facade methods over a private
host IPC endpoint and does not access kernel state directly.

Interface selection updates the running HTTP router without restarting the
listener. Removing an external replacement restores the host's configured
built-in interface at that prefix. Requests already dispatched retain their
router snapshot; subsequent requests use the updated selection. Package stop
closes invocation admission and waits for admitted invocations before signaling
the process, with a 30-second bound or the caller's earlier deadline. A drain
timeout returns an error and reopens admission without stopping the process.
New requests reaching a retiring Package are rejected while it drains; this
does not yet provide uninterrupted traffic during replacement.

Composition resolution rejects two external Interfaces claiming the same
normalized HTTP prefix before installation or lifecycle changes. Prefixes must
be literal, clean URL paths; route patterns, encoded paths, and the kernel's
health, discovery, and peer-gateway paths cannot be claimed by an Interface.
Non-HTTP Interface Packages can omit `config.prefix`.

Host-assigned Package IPC names use bounded digests of canonical Package IDs
so punctuation variants cannot collide. Unix sockets remain in the runtime
data root's private IPC directory; Windows named pipes additionally include the
runtime data root in their digest to separate independent instances. Package
executables and registry artifacts still resolve from the installation root.
The daemon defaults its IPC root to `XALLET_DATA_ROOT`, so two instances
sharing `XALLET_ROOT` do not share Package or Interface-facade sockets.
For a long Unix data path, set `XALLET_IPC_ROOT` to a short private directory;
only sockets move, not state or keys. Use a distinct IPC root for each daemon
and retain that selection across restarts. The host does not fall back to an
unprotected shared temporary socket. Windows also uses the selected IPC root
in its named-pipe identity.
On Unix the final `.xallet/ipc` directory must be an actual directory with
no group/other access. A symlink or overly broad permissions fail startup;
the host does not rewrite an existing directory's permissions automatically.
Endpoint
names are host implementation details and must be supplied to Packages by the
host rather than reconstructed by clients.
Startup refuses an endpoint with a live listener and only removes stale Unix
sockets; regular files and symlinks are preserved. An orphaned live Package after
a daemon crash therefore requires explicit recovery instead of being silently
displaced. Early child exit remains observable to both readiness and shutdown,
so a failed startup cannot consume the only termination notification.
The private Interface-facade listener uses the same startup check: a leftover
non-listening socket can be recovered after a crash, but a live listener or
unrelated file is never replaced.
After a host startup attempt, IPC calls require its admitted child process to
still be present and running. Health checks cannot turn an occupied-endpoint
startup failure into implicit adoption of the existing listener.
Every handshake must match both the selected Package ID and exact version,
including prerelease/build suffixes. A different executable version fails
readiness and invocation even when it advertises the same capabilities.
Invocations must satisfy both the host-selected descriptor and the process
handshake. A process cannot expand the selected kinds, operation capabilities,
explicit surfaces, or secret references. Host selection checks occur before
process invocation and before invocation environment construction.

Composition updates compare the selected manifest's content as well as its
version. Configuration, executable, and capability changes replace the Package
even at the same version. JSON object ordering and whitespace alone do not
trigger replacement. A changed Package's replacement artifact must resolve
before the current process is stopped.

Live composition activation requires newly started Package processes to become
ready. On failure, the host attempts a bounded restoration of the previous
process selection and provider bindings, removing Packages introduced by the
failed attempt. Worker quarantine changes apply only after activation succeeds;
stopped Workers resume through normal desired-state reconciliation. Recovery
errors are reported rather than treating a partial restoration as success.
Changed Packages stop in stable ID order. If recovery cannot stop a replacement,
it does not start the original on that occupied endpoint; failure to restart an
original Package also remains an explicit recovery error. Public recovery errors
identify the affected Package without including provider diagnostics.
Initial daemon startup remains tolerant of failed optional Packages and exposes
their recorded lifecycle state. This is process-level recovery, not a durable
transaction across external effects or a daemon crash. Failure to persist the
accepted composition revision triggers the same process restoration before the
host publishes the new selection. The store retains its previous in-memory
revision, allowing a retry with the same expected revision.

Downloaded artifacts use digest-keyed Package ID and version/artifact directories in
`.xallet/plugins`. Registry IDs and version tags never become native path
components, preventing traversal and filename collisions. Existing artifacts
in the older readable cache layout are left untouched and may be downloaded
again into the new layout; explicitly configured local executables are unchanged.
Changing an artifact URL or checksum selects a separate cache entry even at the
same version, preserving the previously cached executable.

`GET /api/registry/plugins/{id}/status` reads the recorded lifecycle state
without invoking the Package. Configured, failed, and stopped Packages remain
visible; only an unknown Package returns 404. Use the explicit `POST` health
action for a fresh probe. Failure details in lifecycle records remain generic
so status reads do not expose provider credentials or private diagnostics.

The facade method names are deliberately product-level (`v1.status`,
`v1.computers`, `v1.pockets`, and so on). The host validates the calling
Package identity and returns only the same public V1 projections used by the
built-in implementation. This keeps the interface replaceable without making
the public API responsible for runtime/provider mechanics.

## Package state

State uses the normal Package IPC/RPC envelope with `state.get`, `state.put`,
and `state.delete` operations. The state payload is addressed by the calling
Package ID, a logical namespace, and a key. The kernel broker binds the
transport client to that Package ID and rejects cross-Package access. Values
are JSON, bounded to 1 MiB, and mutations may provide an expected version for
optimistic conflict detection.

Observations use the same wire boundary. A Package returns normalized status,
health, readiness, stable native identifiers, and safe resource counts through
an `observe` response; raw provider command output is rejected from observation
and health responses. Package projects do not open the kernel database. The
boundary check enforces this for provider Package directories; the database-
migrator Worker is limited to schema evolution and is not a runtime state
store.

Each Package component owns its provider-specific implementation. Reusable
protocol handlers belong in a public SDK, so one Package never imports another
Package's implementation directory; communication between the Package and
xalletd remains on the versioned IPC/RPC contract.

When xalletd projects an observation into the Computer graph, each Package,
Worker, Container, installation, and relationship carries its
`observedByPackageId` and `observedAt`. The inventory envelope carries the
authoritative `nodeId`; the host supplies these provenance values rather than
trusting a Package to claim another Node. Development fallbacks are attributed
to the local xalletd Package and remain aggregate where host-private detail is
not authorized.

Package observations use `Observation.Packages`. Each entry carries only the
stable Package ID, display name, software kind, source kind, role, version,
health/readiness, and capabilities. Builder Packages use this shape for local
interpreter, runtime, and compiler discovery; the Installer Manager observation
uses it for operating-system installers and language package-manager Managers.
The optional `xallet.builder.v1` intent can also carry declared service
candidates. The Builder Package owns lookup and version probing for those
candidates, so xalletd does not execute service binaries during inventory or
post-install verification.

Builder observation is additive rather than single-provider selection. A
generic observer may provide `runtime.toolchain-observation` for explicitly
configured candidates, while a specialized Builder Package declares a scoped
capability such as
`builder.observe.python`. xalletd invokes every selected Builder Package that
advertises one of these observation capabilities and merges their normalized
Package facts, preserving the observing Package ID as provenance. This lets a
composition add Python, Node, or compiler-specific observers independently.
Family defaults live in those scoped Packages instead of being bundled into the
generic observer. The unconfigured xalletd development fallback may use the
SDK's common candidate set, but that fallback is not a selected composition.

Pocket Builder uses apply the same boundary. xalletd filters observed Builder
Packages by declared capability and version, then resolves the selected Builder
Package and Computer Node through the kernel. The use state retains the safe
resolution trail; executable paths and provider-native probing remain inside
the Builder Package.

Process Worker Loads use the same admission rule when their service declares a
portable `runtime.*` or `build.*` capability. xalletd resolves each declared
Builder requirement before invoking the Worker Package and leaves the Load
blocked when the required Builder Package is unavailable. The selected
Builder Package ID is included in the kernel resolution trail and in the
Worker IPC/RPC request as `builderPackageId`; the Worker Package remains the
active Worker and provider-native executable details stay inside the Builder
or Worker boundary. xalletd persists the selected Builder identity on the live
Worker state, kernel Load observation, and exposes it on the privacy-safe
Computer and V1 software graph; the graph records the selected Builder's
`hosts` relationship to the Worker Package. Distributed Worker placement
performs the same Builder preflight on each candidate Computer, so a Worker is
not assigned to a trusted Node that cannot satisfy its declared runtime.

## Shell Organizer Package

`xallet.io/shell-organizer` owns command-based health probes for declared
Workers through the typed `xallet.shell.v1` contract carried in the normal
Package observation request. The request contains a working directory, command,
and arguments. Environment values are supplied to the one-shot Package
process through the host-only invocation environment and are not serialized in
the request.

Its implementation is the reusable `xallet.io/shell-probe` driver. The
registry-owned `maxArgs` setting is decoded and enforced by that driver; the
kernel only validates that the manifest configuration is an object and passes
it across the Package startup boundary.

The Shell Organizer executes the command and returns only `healthy`, a stable
request ID, and a generic status message. Native stdout, stderr, command
errors, and executable paths remain inside the Organizer. When an explicit
runtime composition is active without this Package, command health probing is
reported unavailable; the in-process command runner is retained only for an
unconfigured development runtime.

Package observations use the same `Observation.Packages` shape. Registry-defined
Package Observer Organizer Packages are implementations that can describe any
configured software. Each registry configuration declares Package identity,
availability, readiness, capabilities, and related Package relationships
without returning application paths. The kernel does not infer software
families from names or contain a software catalog; another registry Package can
replace the candidate set entirely.

Link contexts use the provider-neutral `xallet.link.v1` contract. A Link
Package publishes a trusted `LINK_CONTEXT_AVAILABLE` event containing its
opaque `packageId`, `contextId`, and declared capabilities. The kernel stores
that attachment, applies trust and approval policy, and routes opaque command
payloads through `/api/link/commands/poll` and `/api/link/commands/results`.
The selected Package interprets the capability and payload. Browser commands,
editor commands, mobile actions, and future Link surfaces therefore remain
Package-owned vocabularies rather than branches in xalletd.

Worker Packages use `Observation.Workers` for active work. A Worker observation
contains only Worker identity, Package identity, placement, status, health, and
ownership. Command lines, host paths, process IDs, stderr, and provider-native
payloads remain inside the Worker Package.

Worker event Packages declare the `event-source` surface and return safe,
typed `xallet.worker.event.v1` values in `Result.Events`. Lifecycle events such
as `worker.started`, `worker.stopped`, and `worker.exited`, plus task events
such as `worker.completed`, carry Worker and Package identity, status, time,
and an intentionally bounded normalized payload. xalletd attaches the local
Node and Entity, deduplicates by event identity, persists the event as a
`WORKER_EVENT` control event, and exposes it through the existing control-event
sync/API path. A Worker cannot assign itself to another Node or Entity, and
raw command output remains an action result rather than an event payload.

Interfaces and Link peers can consume those normalized facts with the same
cursor contract used for synchronization. `GET /api/sync/events?after=...`
returns immediately; adding a bounded `waitMs` (at most 30 seconds) waits for
the next durable control event and then returns the cursor-ordered batch.

Approved load-plan shell tasks are Worker actions, not kernel shell mechanics.
When `xallet.io/script-runner` is selected, xalletd translates the declared
platform script into a Worker action request and sends the command intent
through the selected Worker's persistent local IPC boundary. An explicit composition without that Worker
Package blocks the task; the in-process script adapter exists only for an
unconfigured development runtime.

Long-running native process Loads use the separate
`xallet.io/process-runner` Worker Package. Its persistent local IPC process
owns the native process handle and implements `apply`, `observe`, and `remove`
through the `xallet.process.v1` lifecycle payload. xalletd keeps desired state,
authorization, restart policy, quarantine, and Worker identity; PIDs,
process handles, command output, and stop mechanics remain inside the Worker
Package. An explicit composition without this Worker Package reports the
Load as unsupported rather than starting a direct host process.

`xallet.io/webview-organizer` is the Organizer Package boundary for browser
webviews. It carries typed `xallet.webview.v1` attach, observe, action, event,
and close intents over persistent IPC. CDP websocket connections, page-scene
bridges, DOM execution, screenshots, and page events stay in the Organizer
Package; xalletd retains only session identity, authorization, routing, and
normalized state. Its unconfigured development attach path is exposed through
the Package's public facade, so the runtime does not import private CDP or
page-scene subpackages. Browser tabs and profiles that belong to a paired browser
extension remain Link-peer capabilities under `xallet.link.v1`.

`xallet.io/filesystem-observer` owns host and OCI directory usage probes
through `xallet.filesystem.v1`. Private host paths cross only to the selected
Organizer Package; the response contains aggregate bytes and availability,
not directory names or file listings. Explicit compositions without this
Package report usage as unavailable instead of probing the filesystem in
xalletd.

`xallet.io/computer-observer` owns placement-safe host environment observation
through `xallet.computer.v1`. CPU capacity, allocatable memory, network shape,
platform, and containerization are normalized inside the Organizer Package;
native files, interface details, and command output do not cross the boundary.
An explicit composition without this Package leaves those environment facts
unavailable instead of probing them directly in xalletd.

`xallet.io/display-organizer` owns native display actions through
`xallet.display.v1`, including surface lifecycle, capture, input, recording,
and permission onboarding. `permission.open` carries only a normalized
permission identifier such as `windows.screen-capture`; OS settings commands
and platform-specific navigation remain inside the Organizer. An explicit
composition without this Package cannot open native permission settings; an
unconfigured development runtime may use its direct local fallback.

`xallet.io/interaction-engine-organizer` owns interaction-engine provider
transport through `xallet.interaction.v1`. It performs provider discovery,
connection, observation, calls, event polling, disconnect, and WebRTC
signaling. Provider URLs and typed intent may cross the Package boundary, but
bearer values and provider-native HTTP details stay inside the Package.

`xallet.io/network-observer` owns declared HTTP health probes through
`xallet.network.v1`. The request contains only the target URL; the response
contains the HTTP status, latency, and healthy/unhealthy result, never the
response body. Explicit compositions without this Package report URL health
as unavailable instead of probing the network in xalletd.

`xallet.io/application-gateway` owns declared Pocket ingress through
`xallet.gateway.v1`. The kernel prepares a bounded route set and retains
approval, leases, and public route projection; the Organizer binds listeners,
allocates private upstream ports, and forwards TCP traffic only after exact,
short-lived Host Broker permits. `0.0.0.0` is allowed solely for a
kernel-admitted `application` listener scope bound to a Pocket and gateway
Item. An explicit composition without this Package refuses routed Pocket
startup instead of proxying from xalletd.

## Organizer plans and approval

Organizer Packages may return a typed `Result.Plan` from `validate` or `plan`.
The plan has a stable ID, a status, a `requiresApproval` flag, and bounded
`changes` containing only change ID, action, resource label, and safe summary.
It is a request for an environment change, not an instruction to mutate kernel
state or a provider-native command. Plan validation rejects missing identities
and oversized change summaries before the result is accepted.

xalletd projects the plan into the durable Organizer state for the relevant
Pocket, keeps the approval and audit record in the kernel, and blocks `apply`
or `remove` until the plan's approval requirement is satisfied. Once approved,
the kernel sends the original typed intent and authorization context to the
selected Organizer Package. The Package performs the environment work; the
kernel retains the decision, final desired/observed state through its
`LoadStateStore` and `LoadObservationStore` boundaries, and the audit trail.
Runtime-private process, VM, log, and provider diagnostics remain outside
those neutral records.

Worker action requests carry a versioned `xallet.authorization.v1`
`AuthorizationContext`. It binds the action to the Package, Node, Worker,
Container, capability context, and approval reference. The host blocks pending
or denied Worker actions before invocation, and Worker Packages validate the
same context when they run over IPC or RPC. The context is an attestation of a
kernel decision; Packages never access grant tables or approval storage.

The same admission gate applies to selected Manager and Organizer adapters.
Before an installer, OCI Manager, virtualizer, display, webview, interaction,
filesystem, Computer, process, shell, or observation Package is invoked,
xalletd resolves the concrete `manager.*`, `organizer.*`, `builder.*`, or
`worker.*` operation to the selected Package and Node, binds the authorization
context, and only then crosses the Package transport. Adapter code translates
typed protocol payloads; it does not choose a different Package or bypass the
kernel decision.

OCI Load placement follows the same model. xalletd first evaluates the
provider-neutral Computer constraints (fresh inventory, trust, capacity,
engine contract, and local Core anchors), then presents eligible OCI Manager
Packages and Computer Nodes to the kernel as `container.create` candidates.
The kernel selects the candidate and emits a safe resolution trail; placement
assessment exposes that trail without exposing engine sockets, paths, or raw
provider output. A guest Computer is first bound to its trusted host and then
passes through the same `container.create` resolution with that one eligible
Package/Node candidate; it cannot silently fall back to another Computer.

Direct Worker placement uses the same durable contract without fabricating an
OCI runtime. A `DriverProcess` with a selected Worker `Package` is evaluated
against fresh trusted Computer inventories; the candidate must observe that
Package with the Worker role and `worker.apply` capability. The kernel resolves
`worker.apply` across the eligible Package/Computer candidates, and the
placement stores `PackageID` while leaving `EngineID` empty. A signed remote
load command carries that placement to the target, which verifies the same
Package observation before activating the normal Worker lifecycle. A Container
remains an isolation boundary managed by a Manager; a direct running Package
is a Worker on a Computer.

Local Pocket planning uses the same boundary per Item. Engine health,
resource, platform, volume, and device requirements remain runtime eligibility
checks, while the kernel selects among the resulting Manager Package/Node
candidates. The derived `PlannedItem.resolution` records the safe decision;
the portable Pocket specification still contains only its declared intent.

The public HTTP Interface exposes these normalized records at
`GET /v1/computers/{computerId}` under `software`, including `packages`,
`workers`, `containers`, `installations`, and `relations`. The active runtime
composition is exposed at `GET /v1/composition` through a safe Package
projection that omits executable paths, artifact URLs, permissions, and secret
references.

## OCI Manager Package

`xallet.io/oci-manager` is a Manager Package that implements the
`xallet.oci.v1` contract through the normal plugin request `Intent` and typed
`Result.Payload`. It owns Docker, Podman, and Apple Container command
mechanics. The kernel adapter owns only the XRI projection and sends lifecycle
intent through the Package boundary.

The OCI request carries the stable Xallet-owned Container identity separately
from the provider-native instance ID, along with image, resource, network,
volume, health, and command intent. The same contract covers network attachment,
named-volume lifecycle, exec, stats, managed-resource pruning, registry login,
engine events, and managed or observed resource listing. Secret environment
values are deliberately absent; only secret environment names and opaque
one-time `secretDeliveries` cross in the intent. A persistent OCI Manager that
declares `XALLET_RUNTIME_SECRET_DELIVERY` resolves each handle over the private
`xallet.secret-delivery.v1` IPC endpoint immediately before its native command.
The value reaches only the command environment or registry-login stdin and
never a normal Plugin envelope. One-shot Packages retain host-provided startup
environment injection. Container and Worker identity, placement, desired
state, approval, and audit remain kernel-owned.

The `probe` operation returns stable engine identifiers and typed health,
version, platform, capability, limitation, and availability summaries only.
Docker, Podman, and Apple Container command discovery and parsing remain inside
the selected Manager Package. These observations do not grant lifecycle
authority over externally observed resources, and operator output such as logs,
exec, and event streams stays action-scoped inside the Manager boundary rather
than becoming Computer graph state.

When an explicit composition does not select an OCI Manager Package, the
runtime exposes no built-in Docker, Podman, or Apple Container execution
adapter. Native engine adapters are development-only fallbacks for an
unconfigured runtime.

## Peer Route Gateway Organizer

`xallet.io/peer-route-gateway` implements `xallet.peer-route.v1` over
persistent local IPC. Its normal bind request contains the active lease,
Pocket and Item identities, local `.xt` hostname, route protocol, and one
opaque credential-delivery handle. It never contains the generated Basic
credential, target peer URL, request body, or Node signing key. The response
contains only the allocated listener port and safe lifecycle state.

The Organizer validates an exact `NetworkScopePeerRoute` listener permit
before binding `0.0.0.0:0`. For each authenticated local request it buffers at
most 32 MiB, hashes the body, and calls the private
`xallet.peer-route-facade.v1` endpoint with the lease ID, method, relative URI,
and SHA-256 digest. The kernel revalidates the lease, Entity, trusted Main peer,
and HTTPS endpoint; signs the final URI and digest without releasing the Node
key; and returns the public signing headers plus an exact short-lived
`host.network.connect` permit. The Organizer validates that permit immediately
before one non-redirecting HTTPS round trip.

The generated credential reaches the Organizer through
`xallet.secret-delivery.v1`. The resulting credentialed local URL is retained
only as ephemeral Container `SensitiveEnvironment`, so the selected OCI
Manager also receives it through one-time secret delivery rather than normal
Package intent. Explicit compositions fail closed when the Peer Route Gateway
Organizer is absent; the direct proxy is retained only for unconfigured
development and isolated tests. See
[ADR 0004](adr/0004-peer-route-organizer.md).

## Package activation Manager

Package installation and runtime readiness are different observations. A
Pocket that requires an unavailable execution capability may resolve an
installed Manager Package that provides `package.activation` and the matching
runtime capability, such as `runtime.oci.docker` or `runtime.oci.podman`.

The selected Package uses `xallet.package.activation.v1` inside the normal
plugin envelope:

- `observe` reports only installed/ready state, priority, runtime identity, and
  normalized capabilities;
- `plan` returns the exact bounded `host.ProcessIntent` needed to make the
  provider ready;
- `activate` accepts only the matching kernel authorization and Host Broker
  permit, starts the provider, and waits for its declared readiness probe.

An activation that outlives one reconciliation deadline returns `activating`.
The durable Operation remains `running`, and later reconciliation observes the
provider without repeating the start command before the declared activation
timeout.

The kernel creates or resumes a durable `package.activation` Operation and
keeps the Pocket Item in `approval-required` until an approval reference is
present. It refreshes Computer inventory and retries placement after a ready
observation. Provider commands and native output do not enter operations,
Computer records, Pocket state, or public APIs. Activation does not imply that
Xallet owns the provider's lifetime, so there is no automatic deactivate action
in this contract version.

The operator control plane accepts a revisioned composition mutation at
`PUT /api/registry/composition` with `{ "composition": { ... },
"expectedRevision": 3 }`. Xallet resolves and verifies the requested Package
graph, records an audited `composition.apply` operation, activates the selected
Packages, then persists the accepted composition before committing Worker
policy changes. A stale expected revision
is rejected. Worker records are not deleted when their Package is removed;
they are stopped and quarantined until that Package is selected again.
Package activation is preflight-validated before the current composition is
stopped, so an invalid transport or Package declaration cannot leave the
runtime partially dismantled.
Cancellation is checked before lifecycle changes and before persistence. If
the request is cancelled during activation, bounded recovery restores the
previous Package selection without using the cancelled request context. Once
persistence succeeds, the accepted selection is committed; a later client
disconnect does not undo it. This is in-process recovery, not a crash-safe
activation journal; interruption across the activation/persistence boundary
still requires durable recovery work.
Composition revision persistence writes the runtime snapshot only: composition
selection does not mutate graph objects. It must not run an unrelated graph
sync after saving and then roll back only the in-memory revision on a graph
database error. Graph and Worker mutations retain their own synchronization
path. This does not make filesystem snapshots and the graph database one
cross-store transaction.

Observation Packages are also policy-scoped. Local development Packages may
publish the normalized graph directly. A trusted registry Package may publish
only Package summaries until the Entity grants detailed observation for that
Package and Node through `PUT /api/registry/observation-grants`. Untrusted or
non-selected observation sources are retained in the separate
`external_runtime_observations` store and cannot affect placement or
capability resolution. An observer failure is isolated to that Package; the
Computer monitor continues with the remaining sources.

Clients can request the resolution trail for one capability through
`GET /v1/capabilities/explain?id=...`. The response identifies whether the
capability came from the active composition or a Computer observation and
includes safe Package, Computer Node, Manager, Builder, Container, and Worker
identities when those links are observed. It never exposes Package-local
command paths or provider payloads.

## Installer Manager Packages

The Installer Manager contract is `xallet.installer.v1`. A Manager Package
receives only the selected Manager ID, package name, optional binary, and an
approved local recipe; it translates that intent to native package actions and
returns typed responses without native command output or host executable
paths. The generic `xallet.io/installer-manager` remains the unscoped
development fallback for Homebrew, apt, DNF, Pacman, WinGet, Chocolatey, npm,
pnpm, Yarn, pip, Cargo, RubyGems, Composer, and declared shell recipes.

Each provider can instead be selected as its own Manager Package, including
`xallet.io/homebrew-manager`, `xallet.io/apt-manager`,
`xallet.io/dnf-manager`, `xallet.io/pacman-manager`,
`xallet.io/macports-manager`, `xallet.io/snap-manager`,
`xallet.io/flatpak-manager`, `xallet.io/nix-manager`,
`xallet.io/apk-manager`, `xallet.io/winget-manager`,
`xallet.io/chocolatey-manager`, `xallet.io/scoop-manager`,
`xallet.io/npm-manager`, `xallet.io/pnpm-manager`, `xallet.io/yarn-manager`,
`xallet.io/pip-manager`, `xallet.io/cargo-manager`, `xallet.io/gem-manager`,
and `xallet.io/composer-manager`. These Packages also answer typed `catalog`
requests for the Builder recipes they own.

A Manager Package may publish a scoped capability such as
`package.install.action.npm` when it owns one native package manager. The
runtime routes that manager's typed requests to the scoped Package and uses an
unscoped `package.install.action` Package only as the general fallback. This
allows package-manager implementations to be composed independently without
coupling them to xalletd; the naming convention is part of `xallet.installer.v1`.
The development registry includes standalone scoped implementations for every
provider in the installer SDK; each reuses the public installer SDK while
advertising only its own scoped capability. Composition selection determines
which provider Packages are active on a Computer.

The kernel's Builder prerequisite flow selects this Package when the active
composition provides `package.install.action`. If it is not selected, the
kernel reports package actions as unavailable; native command construction and
execution occur only when this Package is selected (or when an explicit local
test adapter is injected). Host-load verification, task-level binary
detection, display encoder readiness, and Builder recipe discovery use the
same Manager boundary; an unconfigured development runtime may use its public
Installer Probe SDK fallback.

## Link boundary

Provider-specific Link actions are not host-daemon mechanics. A paired Link
peer executes its local Package API under the granted capabilities.
`github.com/xallet/xallet/protocol/link` defines the generic `xallet.link.v1` context, opaque
command, and signed poll/result envelopes. `xalletd` keeps the approved Link
Binding, command expiry, durable command state, signature verification, and
audit records; the Link Package owns the provider's context and operation
vocabulary.

This preserves the Package graph without treating a provider context or user
profile as a host Package. The HTTP Interface is only the transport surface
for the Link protocol; it does not contain provider implementation code.

Selecting a Link context follows the same admission rule. xalletd filters
fresh contexts against the declared use, then resolves the selected Package
and Computer Node through `link.context` before persisting the pending
binding. Approval and audit remain kernel-owned; the Link peer still performs
the provider operation. A browser extension is one possible Link Package,
not a kernel-special case.

Link clients advertise a bounded capability set owned by their installed Link
Package. The browser extension derives its available commands from that set
and rejects commands whose required capability is not declared; the native
mobile Link uses the shared mobile capability descriptor for pairing and node
advertisement. The client surface therefore follows the selected Link Package
contract instead of presenting a universal list of operations.

Distributed Pocket container Items use the local planner only to resolve the
receiving Computer's Manager Package foundation. The signed placement command
still owns cross-Computer selection; a receiving Computer may prepare or block
its local Package foundation, but it cannot redirect the Item to another Node.

Composition manifests may declare `trust: local|trusted|untrusted` and
Package `conflicts`. Explicit compositions reject untrusted Packages and
return diagnostics when selected Packages conflict; an omitted trust value is
treated as a local development Package.

Installer observations may additionally include normalized installation records
and Package relationships. `xallet.io/installer-observer` uses these fields to
report which Manager provided an installed software Package; raw installer
listing output remains private to the Package.

Container Manager observations can declare multiple Package roles and a
`runtimeId`; `xallet.io/oci-observer` uses this to identify OCI Managers that
also provide container-building capabilities without conflating them with
Container instances.

Virtualizer observations are Organizer Packages;
`xallet.io/virtualizer-observer` uses this to describe guest-Computer
capabilities. `xallet.io/virtualizer-organizer` owns declared virtualizer
lifecycle commands through `xallet.virtualizer.v1`, including one-shot UTM and
deploy-command actions; command output remains inside the Package process and
the kernel receives only typed lifecycle status. It also owns VM disk
creation, inspection, resize/delete, and snapshot actions through the same
contract; qemu-img output is parsed and kept inside the Package.
For local guests, the same Organizer owns typed `machine.start`,
`machine.stop`, and `machine.status` actions over persistent Package IPC.
QEMU and Apple Virtualization.framework handles remain inside that Package;
the kernel supervises only the returned machine identity, PID when available,
and lifecycle state.

Secret access follows the same rule: descriptors and requests may carry
structured `secretRefs` such as `VERCEL_TOKEN` scoped to `action`, but they
never carry a secret value. The host resolves only declared references into
the Package process environment after capability and approval checks.

## Host capability enforcement

Native Worker actions have a second, explicit boundary after kernel Package
admission. `xalletd` issues an identity-bound authorization context, then the
selected `xallet.io/host-broker` Organizer Package evaluates the required
`xallet.host.v1` capability before the Worker Package is invoked. The request
binds Package, Node, Worker, optional Container, Pocket Item, Load, approval,
and capability identity; mismatches are rejected.

The Host contract protects native process, filesystem, network, display, and
peripheral actions with capability-specific typed intent. A missing or denying
broker blocks the action before native execution and records a safe
Activity/audit decision. An allowed decision carries a short-lived permit
bound to both execution identity and the exact native-intent digest; the
consuming Package validates it immediately before touching the OS.
Environment values, credentials, captured content, typed text, network
payloads, and provider-native device identifiers remain outside the request.
See [Host Capability Broker](host-capability-broker.md) for the capability
matrix and current platform limitations.

## Host lifecycle

The Package host reports `configured`, `starting`, `ready`, `stopped`, and
`failed` states, plus health, restart/failure counts, and lifecycle timestamps.
Selected Packages whose host-specific artifact is unavailable are reported as
`failed` with `health: unavailable` and a generic artifact reason, so the
headless operator can distinguish an unavailable capability from an
unselected Package.
The registry exposes these projections at `/api/registry/plugins`; approved
control operations are available under each plugin's `start`, `stop`,
`restart`, `health`, and `status` endpoints. Current stdio plugins are
one-request processes; IPC Packages remain alive for stateful operations and
are stopped by the host during composition changes.

Worker recovery is host-owned. A failed Worker action preserves the desired
state and schedules a bounded exponential-backoff retry according to the
manifest's recovery policy. When the retry limit is reached, the host marks the
Worker as quarantined with a safe reason and stops automatic reconciliation;
an explicit `start` or `stop` clears the quarantine. Worker Packages perform
the work but do not own retry counters or quarantine state.

## Worker handoff

Worker handoff uses the neutral `xallet.worker.handoff.v1` contract over the
same IPC/RPC boundary. A handoff carries Worker, Package, source Node, target
Node, Pocket, Item, desired-state, and authorization identities; it never
transfers a process, host path, credential, or provider-native payload. The
kernel admits stateless `restart` handoff only when the runtime opts into it.
Stateful Workers must use `checkpoint`, and the target policy plus the Worker
Package must explicitly allow it. A checkpoint is a bounded JSON value in the
neutral `xallet.worker.checkpoint.v1` contract, bound to the Worker and Package
identity and protected by a SHA-256 digest. The source Package exports it and
the target Package imports it before the target lifecycle `apply` operation.
The current distributed runtime still treats this as stop-at-source and
recreate-at-target coordination; live process migration, host-volume copying,
and implicit state movement are not part of the contract. Checkpoints larger
than 4 MiB belong in a separately addressed, approved storage Package.

The runtime implements this as a signed two-phase RPC: the source persists a
requested record and sends a signed prepare command, the target validates the
source Node, authorization, Pocket intent, Package availability, and kernel
handoff plan, then persists a prepared record. The source stops its Worker
before signing activation; the target starts the recreated Worker with a
kernel-issued authorization context and advances its record to committed.
Both Nodes retain the same handoff ID and idempotency key, so retries resolve
to the durable operation instead of creating a second Worker operation.
The product interface exposes these records at `/v1/worker-handoffs`. It can
cancel a requested handoff locally or cancel a prepared target through the
same signed boundary. If source stop completed but activation delivery failed,
the source record remains `source-stopped` and the interface can safely resume
activation; ambiguous post-start cancellation remains refused.

## Registry trust

Package manifests may carry an `xallet.registry.signature.v1` Ed25519
signature. The signature covers the canonical manifest with the `signature`
field removed and binds the manifest to a configured `keyId`. Local development
manifests remain usable without signatures. A host can require signatures for
manifests labelled `trust: trusted` with `XALLET_REGISTRY_REQUIRE_SIGNATURES=true`
and provide a JSON key map through `XALLET_REGISTRY_TRUST_KEYS`, either inline
or as a file path: `{ "team-key": "base64-ed25519-public-key" }`. Unknown or
invalid keys fail composition loading before a Package is installed. Host-specific
artifacts may additionally declare a SHA-256 digest. xalletd verifies that
digest for downloaded artifacts and for an already-present local executable
before starting the Package; a mismatch fails closed.
