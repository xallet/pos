# Computer Runtime Model

> Software vocabulary is defined in the
> [Software Package Model](software-package-model.md). This document retains
> the lower-level placement and reconciliation model.

Status: target architecture. This document defines the vocabulary and ownership
model that runtime changes must follow while Xallet is in development.

## Purpose

A **Computer** is a host environment observed by Xallet: a Mac, Windows PC,
Linux server, or a guest environment created by a virtualizer. `xalletd` runs
on a Computer. It is therefore the local control plane for that Computer, not
an external service which merely points at one.

Computer observation is bounded as one operation: toolchain, package, display,
and host-object checks share the caller's deadline (or a short local default).
A stalled local manager command therefore yields a partial observation rather
than stalling Pocket reconciliation or an inventory refresh indefinitely.

The model is deliberately small:

```text
Computer
  ├─ Packages
  │   ├─ Organizers
  │   ├─ Managers
  │   ├─ Builders
  │   └─ Workers
  ├─ Packs
  │   ├─ Worker Packs
  │   └─ Container Packs
  └─ Packets
      ├─ Volumes
      ├─ Networks
      └─ Peripherals
```

Every software unit observed on a Computer is a **Package**. Its role describes
what it does and includes Worker when the software can perform active work.
An active Worker Package instance is a **Worker Pack**. A **Container Pack** is
an optional Manager-created isolation boundary around one or more Worker Packs;
it is not a Package role. Packs are therefore their own Computer branch rather
than being nested into Packages or split into a separate Container branch.

Every observed non-software unit made available to that work is a **Packet**.
A Packet is a Volume, Network, or Peripheral. “Resource” remains an
implementation term for concepts such as CPU/memory limits and provider-native
objects; it is not the name of this product branch.

```text
Organizer → Manager → Builder → Worker Package
Manager ──creates/manages──> Container Pack ──contains──> Worker Pack
Package or Pack ──uses──> Packet
Observer Package ──observes──> Packet
```

This is an operational relationship, not an assertion that an Organizer owns
the Computer or that a Container is software. Container Packs are runtime
topology materialized under a Pocket's Load when a Manager selects isolation.
They remain visible in the Computer's Packs branch and connect to Worker Packs
through `contains`.

### Packet observation

Packet observation crosses the versioned `xallet.packet.v1` Package contract.
The kernel does not inspect filesystems, enumerate network interfaces, or
query display APIs itself. The active composition selects Organizer Packages
by the `packet.observe.volume`, `packet.observe.network`, and
`packet.observe.peripheral` capabilities:

- the Filesystem Observer reports `packet:volume:system`;
- the Network Observer reports `packet:network:computer`; and
- the Display Observer reports `packet:peripheral:display`.

The kernel does not reserve those capabilities to built-in Package IDs. More
than one selected Organizer may contribute a Packet kind, allowing separately
installed peripheral, storage, or network observers to extend the Computer
without changing `xalletd`.

These IDs are Xallet-owned and stable within a Computer. Observations contain
kind, product name, availability, capabilities, observer Package, time, and an
optional kind-specific summary:

- a Volume may report system/local scope plus total and available bytes;
- a Network may report online/private state and aggregate interface count; and
- a Peripheral may report a class and count.

Paths, interface names, IP/MAC addresses, hardware serials, device names,
display handles, and provider-native IDs do not cross the Package boundary. An
Organizer's successful observation creates an `observes` relationship to its
Packet. Package and Worker `uses` relationships can connect active work to the
same Packet identity.

The Process Observer similarly reports only aggregate process count and probe
status. Its native implementation covers macOS, Linux, and Windows; no process
name, command line, executable path, owner, or environment value crosses the
Package boundary.

The Packet set is replaced on each Computer refresh. A Packet omitted by the
next observation is removed instead of remaining as stale environment state.
The normalized Package/Pack/Packet projection is stored in the embedded CTX
graph library, which supplies atomic replacement, revisions, cursors,
snapshots, and resumable watches. The observation envelope retains
non-graph runtime evidence and repairs CTX at startup if a process stopped
between the two durable writes, so every interface reads the same semantic
graph after restart. Xallet—not CTX—continues to define and validate the
Package roles, Pack kinds, Packet kinds, and allowed relationships.

## Terms

### Computer

A Computer is the privacy-safe observed execution environment owned by a Host
or Guest Node. It has no separate entity identity: its owner is the Node. It
contains platform, architecture, CPU count, total memory capacity where the
host can report it safely, display, redacted network shape, and the runtime
facilities that are currently usable.

Computer process monitoring is aggregate only: a status, count, and observation
time show whether the host-process scan is usable. Process names, PIDs, parent
relationships, arguments, and executable paths never enter the Computer
record, replication stream, or Pocket placement view.

The exception is identity, not privacy: when Xallet starts a direct process for
a known Pocket Load, it can safely record a Worker Pack linked to that Load's
registry-backed Worker Package. The observation still excludes PID, command,
arguments, executable paths, and arbitrary neighboring processes. `xalletd`
is represented as an Organizer/Manager/Worker Package plus its active Worker
Pack.

Every Computer also has a derived health summary: `healthy`, `degraded`, or
`stale`. It records whether inventory is fresh, available runtime, managed
container, and externally observed-container counts; unhealthy managed and
external-container counts; aggregate managed and external CPU/memory use; and
safe reasons. This is the operator's compact view; detailed inventory remains
available for planning.

The summary separately reports `readyRuntimeCount` and `placementReady`.
An observed Container Manager Package means its software command is installed;
it does not mean the corresponding daemon, machine, or platform service can
accept work. `availableRuntimeCount` counts runtime services that answered an
engine probe, while `readyRuntimeCount` counts those that are also healthy.
`placementReady` is true only when the Computer is fresh and at least one
observed OCI engine satisfies the same readiness rule used by placement (not
unavailable, failed, unhealthy, or degraded). This lets an operator distinguish
installed Container tooling from a Computer that can accept a new container
Load.

When a Pocket needs an OCI runtime and only the Manager software is installed,
Xallet may ask an activation Manager Package to make that service ready. The
provider is selected by `package.activation` plus `runtime.oci.<engine>`; names,
commands, application paths, and readiness probes remain in registry config
and the selected Package process. The process returns a bounded activation plan
over `xallet.package.activation.v1`. The kernel records a durable
`package.activation` Operation, requires Pocket approval, and asks the Host
Broker to authorize that exact process intent before apply. Once ready, Xallet
refreshes Computer inventory and retries the unchanged Pocket plan.

Activation establishes readiness, not ownership of the external application.
Xallet therefore does not stop OrbStack, Docker Desktop, Podman Machine, or a
similar Manager merely because a Pocket stops; a future lease model may stop a
provider only when Xallet can prove it started and exclusively owns it.

When placement is not ready, `placementReasons` says why without copying an
engine command error, socket path, address, or other host-private detail. The
current reasons distinguish stale inventory, no installed Container Manager,
installed Manager Packages whose runtime services are unavailable, and runtime
services that answered but are not healthy enough for new placement.

`GET /v1/computers` is the compact entity-wide operator view. It lists every
runtime Node in the active entity with its trust, last-seen, Computer health,
inventory observation time, and safe Manager/Package/Link-context/guest
counts. Its `loads` summary separately counts current-placement, unplanned
local, and historical observations, as well as fresh and stale observations.
Desired-running, running, starting, blocked, failed, and unhealthy totals cover
current placements and local unplanned Loads that the Computer is actually
operating. Historical records remain visible for diagnosis after a Load moves
but are not presented as work currently assigned to that Computer. A host that
has not yet published inventory is shown as `unknown`, not silently omitted.
`GET /v1/computers/{id}` is the full privacy-safe Computer inspection endpoint
and returns its Packages, Packs, Packets, and relationships in one response.
Legacy planning and peer-protocol diagnostics remain behind `/api` and are not
the product model.

`GET /v1/loads` and `GET /v1/loads/{id}` provide the corresponding safe Load
views. They return Pocket/Item identity, desired and current state, health,
instance count, placement, and observation state without exposing process data,
VM internals, provider-native identifiers, or logs.

Before creating or moving an OCI placement, an operator can use
`GET /api/loads/{loadId}/placement/candidates`. It is read-only and evaluates
the same trusted Computer inventories, runtime readiness, resource capacity,
and Pocket XNI/XSI anchors as the placement planner. Each candidate reports
only its Computer identity, selected runtime identity when eligible, and a
safe reason when blocked. It gives an actionable answer to “why cannot this
Load run there?” without exposing runtime-native or workload-private data.

`PUT /api/inventories/local` is an explicit refresh action. Once the probe is
persisted, Xallet wakes Pocket reconciliation immediately, so Items blocked on
an OCI engine, Manager, Package, or display foundation are reevaluated without
waiting for the periodic monitor interval.

The same wake occurs after a trusted peer's `HOST_RUNTIME_INVENTORY_UPDATED`
replication event is applied. This makes remote Computer changes useful to
placement and reconciliation immediately, while unrelated replicated records
do not wake the Pocket loop.
The local reconciler refreshes this monitor every 30 seconds and on explicit
inventory refresh requests. A health-status transition is audited and emitted
to the control plane as `COMPUTER_HEALTH_CHANGED`.

In a multi-Computer entity, the elected coordinator also materializes elapsed
time for peer inventories. When a peer's report crosses the freshness limit,
the coordinator persists the `stale` state, audits it, and replicates the
updated Computer record. A renewed inventory similarly persists and audits
recovery. Without an elected coordinator, multi-host members do not compete to
make that entity-wide decision; a sole host monitors itself.

That coordinator pass also expires remote Link attachments by their own
90-second heartbeat deadline. A peer Computer can therefore never keep showing
an `available` Link context merely because its last replicated inventory is
still stored; the context becomes a durable, audited `stale` observation too.

Link contexts have a separate, shorter-lived attachment clock. A paired Link
Package reports availability every 30 seconds; after 90 seconds without a
heartbeat its Computer attachment is materialized as `stale`, audited, and any
bound Link proxy Load becomes `blocked`. A Link heartbeat refreshes only that
attachment. It never refreshes the Computer inventory timestamp or masks
stale OCI, Manager, Package, display, or package observations.

Managed-container telemetry is similarly scoped. It updates the safe health,
resource, and lifecycle observations of Xallet-owned containers, but it does
not refresh the full Computer inventory timestamp. Only an actual Computer
probe may make an engine, Manager, Package, display, or package observation
fresh again.

Each container scan rebuilds Container and contained-Worker edges from current
engine evidence so removed Containers do not leave stale graph relationships.
For a managed Container, the persisted Pocket Load supplies the registry
service identity used for its Worker Package. External Containers use stable
local hashes and generic image-backed Worker Packages, preserving observation
without disclosing or adopting engine-native identities.

Guest Computer lifecycle is scoped in the same way. Starting, stopping,
updating, or binding a guest changes that guest attachment and its parent
relationship; it cannot make the parent Computer's inventory fresh. Direct
local OCI and virtualizer resolution reject a stale Computer inventory before
they can authorize new execution.

The same freshness boundary applies to Pocket foundations. A remembered OCI
engine, OCI display surface, or virtualizer Organizer does not remain usable once
the Computer inventory becomes stale: dependent Core Items turn `blocked` and
their consuming Loads do not start until a fresh inventory confirms the
foundation again.

Portable Package requirements follow that rule as well. A cached
`runtime.*`, `build.*`, `oci.*`, or `virtualization.*` Package may describe the
last known Computer state, but cannot satisfy a Load while the inventory is
stale. The resolver returns `blocked` until a fresh probe confirms the Package.

Core diagnostics keep this distinguishable from a real capability failure. A
`blocked` Item explicitly says when its Computer inventory is stale; only a
fresh observation that lacks a usable engine, display, or Manager reports that
the foundation itself is unavailable. This lets an operator choose between
refreshing the Computer monitor and changing Pocket requirements.

When trusted Computers are otherwise compatible for an OCI placement, Xallet
prefers one with complete, fresh CPU-and-memory container-resource metrics, then lower
aggregate managed-and-external container CPU pressure and memory use, before
using last-seen time as a tie-breaker. Total host memory capacity gives the
operator useful context for that aggregate without exposing process details.
When both candidate Computers report capacity, CPU use is compared per logical
CPU and memory use as a share of total memory; otherwise Xallet retains the
conservative raw-metric comparison rather than inventing a denominator.
Declared OCI CPU and memory limits are also an eligibility boundary: if a
Computer reports capacity and the request exceeds it, Xallet rejects that
Computer with the exact resource reason. A missing capacity observation does
not become a fabricated limit. The same check runs before a local OCI Load or
Pocket composition reaches an engine adapter, so local materialization cannot
bypass the distributed placement rule.

On Linux, CPU and memory capacity are cgroup-aware: when xalletd runs in a
container with a CPU quota or memory limit, Xallet uses the lower effective
cgroup budget rather than the physical host total. Logical CPU count remains
topology information; effective CPU capacity can be fractional (for example
`1.5`) and is the scheduling/limit boundary. This keeps a containerized
Computer from advertising capacity it cannot actually allocate.

Resource strings themselves are validated at Pocket planning time: CPU must
be a positive number, memory a positive byte size, and `pidsLimit` nonnegative.
Xallet therefore returns a portable manifest error instead of deferring a
malformed limit to whichever OCI CLI happens to run the Load.

An available OCI runtime is not automatically a placement target: `unknown`,
missing, `degraded`, `unhealthy`, `failed`, and `unavailable` runtime health
exclude new placement and remote command activation until a fresh healthy
observation is reported.
For a desired-running local OCI Load, this is a `blocked` condition rather than
a failed-start/restart loop; reconciliation resumes the Load when the Computer
reports a ready runtime again.
After the affected Load's execution lease expires, the explicit failover action
may also move it away from a freshly reported degraded or missing runtime; a
live lease always prevents that move.

Storage is a deliberate exception to that portability. When a Pocket Item uses
an XSI Storage Core, its first placement anchors `local-durable` storage to the
selected Computer and `engine-local` storage to that Computer's selected OCI
runtime identity. A later placement, guest change, or failover that would cross
that anchor returns a conflict explaining the Pocket, Item, storage Core, and
current Computer. Xallet does not silently recreate or copy the data. An
operator must keep it in place until a future XSI export/import or replication
operation, with an explicit consistency policy, has completed.

Networking has the equivalent boundary. Native OCI networks are anchored to a
Computer and runtime; the current Xallet gateway and `.xt` names can bridge
engines only on that same Computer. A Pocket Item using either network form
cannot fail over or be replanned to another Computer until an explicit
entity-wide XNI tunnel is available. The failover assessment reports that
constraint before an operator attempts recovery.

Recovery remains portable intent: a Load's `restart.mode: never` is honored as
an absolute no-automatic-restart policy. A health failure is recorded as
`failed` with its diagnostic message and requires an explicit operator action;
it does not become a backoff/restart loop.

`GET /api/loads/{loadId}/placement/failover` provides this decision as a
read-only assessment before `POST`ing the same path to make a new placement.
When the Load is desired-running, that `POST` also attempts to restore it on
the replacement Computer. Off-device restoration remains grant and
approval-gated: a pending or unavailable authorization is returned alongside
the durable replacement placement instead of starting work without consent.
Entity ingress uses the same invariant: it selects a target only when that
Computer has a fresh healthy observation for the current placement revision.
An old target is excluded immediately after a replacement placement is made.

A virtualizer can create a guest Computer. That guest is a distinct execution
environment, with its own Packages, Packs, and Packets.

The parent Computer records only the guest's Xallet-owned identifier,
virtualizer Package, lifecycle state, and (once explicitly bound) its trusted
guest host-node ID. The guest's own `xalletd` publishes its Packages. This
preserves the boundary: the parent never infers a guest address,
copies a guest disk path, or treats a VM process as an OCI engine.

### Package roles

The role is a functional classification of a Package. A Package may expose
more than one role when it genuinely performs more than one function; the
inventory records each role rather than inventing duplicate software objects.

- **Organizer** — coordinates or exposes the execution environment. Examples
  include shells, webviews, native display surfaces, filesystems, networks,
  and virtualizers.
- **Manager** — installs, supervises, hosts, or controls software. Examples
  include browsers, installers, package managers, and container managers.
- **Builder** — provides a runtime or execution engine. Examples include
  Node.js, Python, V8, Java, compilers, and workflow engines.
- **Worker** — performs the actual user, business, automation, or service
  function. Examples include web applications, scripts, agents, background
  jobs, and data processors.

These roles replace the former use of Package as a general product category.

### Manager

A Manager is an installed application or control surface that Xallet can
observe and, when approved, invoke on a Computer. It is the *means* by which a
capability is supplied or controlled.

Manager types include:

- **installer** — Homebrew, Apt, Winget, Nix; installs or updates software;
- **package-manager** — npm, pnpm, Yarn, pip, Cargo, RubyGems, Composer;
  installs or updates language and project tooling;
- **browser** — Chrome, Firefox, Safari; supplies browser capability and, when
  paired, a live browser context. The observed browser Manager also exposes a
  known bundled web engine such as V8, SpiderMonkey, or JavaScriptCore as a
  Builder Package;
- **virtualizer** — OrbStack, WSL, Docker Desktop's virtual-machine facility;
  supplies virtualized execution environments.

OCI engines—Podman, Docker Engine/Desktop, containerd, and Apple Container—are
Container Managers. Likewise sh, bash, zsh, PowerShell, and Windows `cmd.exe`
are Organizer packages: they expose shell execution rather than being Workers.

The type describes the Manager's role, not who installed it. For example,
Homebrew may install Chrome, but Chrome remains a Browser Manager and Homebrew
remains an Installer Manager.

### Builder capabilities

A Builder Package provides a reusable, versioned execution capability. It is
not a program instance and not the installer which supplied it.

Examples include:

- `runtime.python@3.12`, `runtime.php@8.4`, and `runtime.node@22`;
- `build.go@1.24` or a compiler/toolchain capability;
- `virtualization.linux`; and
- `oci.containers`.

A Package records which Manager supplied or verified it when known. OCI Packages
instead record the runtime identity that implements them. The same Package may be
supplied by different Managers on different Computers: Python can come from
Homebrew, Apt, Nix, or the operating system.

Xallet software Packages are not OCI image filesystem packages. Documentation and
APIs must refer to the latter as **image packages**.

### Pack and running state

A Pack is an active runtime unit. A Worker Pack is the active form of a Worker
Package; a Container Pack is a Manager-created isolation boundary. Xallet
observes Pack lifecycle, health, resource usage, start time, capabilities, and
events. A Worker Pack may run directly on a Computer, inside a virtual
Computer, or inside a Container Pack. The same Package may produce multiple
Worker Packs.

### Container

A Container Pack is a concrete isolated application environment created and
managed by a Container Manager for a Pocket Load. It has processes,
configuration, mounts, networks, and a lifecycle. It contains Worker Packs; it
is a Pack, but not a Package or a separate Computer inventory branch.

Runtime monitoring reports Xallet-managed Container Packs and, where an engine
supports it, externally owned Container Packs in the Computer's Packs branch.
Only managed Packs are connected to Xallet Load lifecycle. External Container
Packs are strictly observed: they receive a separate opaque observation ID and can
contribute safe aggregate resource pressure when both CPU and memory samples succeed,
but Xallet never controls,
restarts, removes, prunes, or treats them as Loads. Their unhealthy state does
not mark Xallet's runtime degraded. Neither kind replicates an engine-native
container ID, environment, name, labels, logs, or mount path.

The same ownership boundary applies to OCI Networks and Volumes. Xallet lists
Xallet-managed resources for lifecycle work, while the Computer monitor may
also expose opaque, read-only observations of externally-owned Networks and
Volumes. Their names, labels, mount paths, and engine-native IDs never enter
the Computer record, and observation alone never makes them available to XNI,
XSI, pruning, or lifecycle operations.

Computer health includes separate managed and external counts for Container
Packs, Networks, and Volumes. Those counts describe environmental shape only; external
resources never affect Xallet workload health or grant control authority.

A Computer is placement-ready only when its inventory is fresh and at least
one OCI runtime is explicitly observed as `healthy`. An available runtime with
unknown, missing, degraded, failed, or unavailable health remains visible for
diagnosis but cannot start new Loads. Container pressure is used for placement
only when every available OCI runtime has completed its container scan and
every running Container has both CPU and memory samples; otherwise pressure is deliberately
shown as unknown rather than reported as zero.

When a Pocket Item cannot be placed, Xallet returns the per-engine reasons in
the placement result: for example, an unknown runtime health, a degraded
engine, or the capability the otherwise healthy runtime is missing. This keeps
the Computer operator view actionable without assuming a replacement runtime.

Runtime diagnostics in the Computer record are normalized categories such as
`runtime connection is unavailable` or `runtime probe timed out`. Raw OCI CLI
output is not stored there, because it can reveal local socket addresses,
filesystem paths, user names, or registry endpoints.

`POST /api/engines/probe` is an explicit operator refresh. It returns success
only after the engine result and OCI resource observation are persisted to the
local Computer record, then wakes Pocket reconciliation. A persistence failure
is reported as an error rather than presenting a transient CLI probe as a
monitor update.

Observed timestamps tolerate up to one minute of trusted-Computer clock skew.
An observation further in the future is invalid: it cannot make a Computer
placement-ready, keep a Load fresh, postpone failover, or keep a browser
context eligible. This prevents a skewed or malformed peer timestamp from
freezing operational state indefinitely.

Container CPU and memory pressure is considered only when the scan is both
complete and fresh. A later Computer inventory update cannot make an older
container sample look current; until a new scan succeeds, placement treats
resource pressure as unknown. The Computer health record gives the reason:
incomplete scan, stale/future scan, or a running Container with incomplete CPU
or memory metrics. Those explanations carry no native IDs, names, paths, or
process data.

The `ociResourceObservation.engines` field makes an incomplete scan actionable:
each available runtime reports separate safe outcomes for Container, Network,
and Volume enumeration—`complete`, `partial`, `unavailable`, `unsupported`,
or `timed-out`—plus an observation timestamp. It deliberately carries neither
CLI failure text nor engine-native resource identities. The full engine record
remains the separate place for its normalized runtime diagnostic.

`ociResourceObservation.complete` means all three resource classes completed
for every available runtime. Its `containerComplete`, `networkComplete`, and
`volumeComplete` fields keep those boundaries explicit. Placement pressure uses
only fresh `containerComplete` telemetry: a host must not pretend its Network
or Volume view is complete, but an unavailable external-volume scan does not
discard otherwise complete Container CPU and memory samples.

Engine discovery is independently bounded as well. If one OCI adapter ignores
cancellation or stalls, its result becomes `unavailable` with a timeout
diagnostic while the rest of the Computer inventory remains available to the
operator and Pocket reconciler. Xallet keeps that adapter single-flight while
it is still stuck, so repeated monitor ticks do not accumulate background
probes; they report that the prior probe is still running.

Only an OCI runtime Package creates Containers through its engine adapter. A
virtualizer can provide the guest environment in which that runtime operates,
but does not by itself create application Containers.

```text
Docker Desktop Virtualizer Organizer
  └─ supplies virtualization.linux
Docker OCI runtime identity
  └─ provides oci.containers Package ─creates→ Telegram Container
```

On native Linux, Podman can supply `oci.containers` directly, without a
virtualizer.

For a guest, the path is deliberately explicit:

```text
parent Computer
  └─ Virtualizer Organizer ─creates-computer, controls-computer→ guest Computer
       └─ trusted guest xalletd Sync peer on a Guest Node
            └─ guest OCI runtime Package ─creates→ guest Container
```

The guest binding is an explicit action, not a guessed network relationship:

- a Computer action or Kernel SDK call binds `{ "hostNodeId": "..." }` after
  the guest Sync peer is trusted; and
- capability explanation or the Kernel SDK resolves the guest OCI engine
  without starting a Container.

An OCI load can then explicitly select that guest at placement time:

- `PUT /api/loads/{loadId}/placement` with
  `{ "guestComputerId": "computer:guest/..." }` resolves only the guest's
  bound, trusted host and its fresh OCI inventory. The stored placement keeps
  both `targetNodeId` and `guestComputerId`.
- Normal desired-state dispatch then sends the signed, approval-gated command
  only to that target host. The guest Computer ID is part of the signed command
  and idempotency identity, so the command is rejected if it does not match the
  current placement. The command also carries the coordinator-signed complete
  placement, allowing the target to admit that exact revision before ordinary
  placement replication arrives; an older or conflicting local revision is
  rejected.

This controls the `xalletd` running inside the guest; it does not try to reach
the guest OCI daemon through the parent virtualizer process.

The parent ownership is enforced again when Xallet dispatches a guest-targeted
Load: the guest must still be running, bound to the exact trusted executor,
freshly reporting the selected OCI engine, and controlled by the same local
parent Computer. A stopped, rebound, stale, or incompatible guest blocks the
command instead of allowing it to fall through to an unrelated host.

For the full implemented lifecycle, API contract, QEMU handoff, adapter status,
and change checklist, see [Guest Computer Execution](guest-computer-execution.md).

### Guest enrollment

For a running, unbound guest, a Computer action or Kernel SDK call creates a
short-lived Guest Computer enrollment bootstrap.

The response contains a one-time host-only pairing token, the parent/guest
identifiers, and claim/inventory URLs. It is a secret handoff, never manifest
or Computer data. Guest IDs must be URL path-escaped because their normal form
contains `/`.

QEMU provisions this automatically through an `fw_cfg`
`opt/xallet/guest-enrollment` file. A Linux guest `xalletd` reads the standard
firmware path when `XALLET_GUEST_ENROLLMENT_FILE` is not explicitly set. At
startup it signs the claim with its new local node key. The parent admits that
exact claim, promotes the resulting host to trusted, binds it to the guest
Computer, accepts the guest's signed privacy-safe inventory, and removes the
parent-side file.

Other hypervisors can provide the same JSON through their normal config-drive
or cloud-init mechanism. This is deliberately separate from the portable
workload manifest and never puts the token in a QEMU command line, environment
record, or load state.

### Organizer

An Organizer is an Xallet control component executing on a Computer. Registry
Services define organizer behaviour; a Pocket requests that behaviour; the
active Organizer runs in the selected Computer's Xallet runtime.

An Organizer coordinates desired state. For example, it can select Homebrew,
ask for approval, install Python, refresh the Computer inventory, and verify
that `runtime.python@3.12` is available. It does not turn into a container and
does not make a Manager part of a Pocket's portable definition.

## Service and Pocket Boundary

These concepts have separate responsibilities:

```text
Registry Service  = reusable definition of what Xallet can do
Pocket Item       = desired use of a Service in one composition
Computer          = local environment where it can happen
Organizer         = local Xallet component that reconciles the request
Manager           = local installed mechanism it invokes
Package/Container   = resulting available foundation or application instance
```

A Service declares reusable capabilities, approved runners, and
manager/package requirements. A Pocket Item can use that Service, or it can use
an explicit Organizer command plan when the Pocket itself owns the
provisioning logic. Both paths execute through the selected Computer's Xallet
runtime and Managers.

Pocket-owned commands are deliberate and visible, not hidden package setup:

- each command declares its intended shell and platform variant;
- each Computer-changing command is approval-gated by default;
- execution, output, selected Manager, and verification are audited; and
- the Item still declares the Package or Container outcome it expects Xallet to
  verify afterward.

A Pocket must never embed a host path, browser profile, secret value, or an
engine-specific private identifier. Platform-specific commands are allowed
only as explicit Organizer intent, comparable to a reviewed CI workflow—not
as an unstructured escape hatch in a general workload Item.

Across trusted peers, Xallet replicates a Pocket's portable intent—its
identity, composition, Items, and declared desired intent—and a privacy-safe
Load observation: Load state, desired state, health status, instance count,
placement revision, and freshness timestamp. It does not replicate host-local
diagnostic messages, runtime-native identifiers, process or VM details,
organizer progress, or a selected runtime. A receiving Computer materializes
compatible Loads stopped and only executes one after accepting a signed
placement command. Replication makes a Pocket definition available across the
entity; it is not a replica count or an automatic deployment instruction.

For a real Pocket Item, the stable Load ID derived from its Pocket ID, Item
configuration, and replica ordinal is also the command boundary. A remote
command carries the matching portable intent and signed placement together,
so the target can establish the exact Item context even when background
replication is late. Legacy standalone Loads keep their normal direct command
path; Xallet does not pretend their implicit compatibility Pocket is portable
user intent.

An off-device command also carries its exact approved authorization inside the
same coordinator signature. The target persists and validates that approval
against the Load, action, and placement revision before activation, so a first
command never waits for ordinary approval replication or bypasses consent.

Every placement persists its `pocketId` as part of its control-plane record;
it is never reconstructed from a receiving Computer's local runtime map. This
keeps approvals, leases, observations, and remote command idempotency bound to
the same Pocket across peers.

Placement revision is monotonic across replication. A delayed earlier revision
cannot overwrite a later failover based on wall-clock time, and conflicting
same-revision records are ignored until the coordinator issues a new revision.
Route leases use the same monotonic revision rule for routing changes, while
allowing normal expiry renewals from the same source and target.
Observed Load status is ordered by placement revision as well, so a delayed
failure report from a former Computer cannot replace a newer target's health
or running state.

Examples:

```text
Pocket asks for Python
  → Organizer uses an Installer Manager
  → runtime.python@3.12 Package becomes available

Pocket-owned Python setup
  → `xallet.shell` Organizer runs the Pocket's approved platform command
    using its declared shell variant and, when requested, an Installer Manager
  → runtime.python@3.12 Package is verified afterward

Pocket asks for a webhook service
  → planner selects a local OCI engine
  → Xallet resolves Computer → OCI runtime Package → engine adapter
  → the selected Package creates the service's Container

If that Package is unavailable, the Pocket Item is `blocked` with
the missing foundation recorded in its derived runtime state. It does not
silently choose a different engine or retry in a loop.

Pocket asks for a Link capability
  → a selected Package exposes a paired, approved Link context
  → Xallet uses that context without recording provider-private data
```

The built-in `xallet.shell` Organizer uses this portable shape:

```yaml
- id: prepare-python
  kind: organizer
  source: xallet.shell
  approval: required
  configuration:
    commands:
      - id: install-python
        # Optional. An explicit installed Manager used by this command.
        # The shell remains an Organizer execution variant.
        manager: manager:homebrew
        run:
          darwin:
            shell: zsh
            script: brew install python@3.12
          linux:
            shell: bash
            script: sudo apt-get install -y python3
          windows:
            shell: cmd
            script: winget install Python.Python.3.12
    verify:
      packages:
        - runtime.python>=3.12
```

The first command Organizer implementation verifies Packages. Container outcome
verification remains a later extension of the same explicit Organizer model.
Use `shell: cmd` for a Windows command that must work without PowerShell;
`auto` intentionally remains PowerShell-oriented so it never reinterprets a
PowerShell script as CMD syntax.

## Ownership and Privacy

- A Computer exposes its observed Packages, Packs, and Packets. Container
  boundaries are represented as Container Packs belonging to the Pocket Loads
  that created them.
- Xallet owns organizer decisions, approvals, audit, Pocket intent, and the
  desired/observed state associated with that intent.
- Managers never grant authority by themselves. Existing node trust, grants,
  approvals, and route checks remain authoritative.
- Computer inventory never persists paths, browser profiles, tabs, URLs,
  cookies, tokens, host names, IP addresses, or MAC addresses merely to report
  availability.

## Required Relationships

The Computer graph should express these relationships explicitly:

```text
Organizer Package ──coordinates──> Manager Package
Manager Package ──hosts──> Builder Package
Builder Package ──runs──> Worker Package ──instantiates──> Pack
Manager Package ──creates──> Container Pack
Container Pack ──contains──> Worker Pack
```

This lets Xallet explain why work is unavailable: the Manager Package is
missing, a Builder Package is unavailable, the OCI Manager Package is
unhealthy, approval is required, or a
virtualized guest is unavailable.
