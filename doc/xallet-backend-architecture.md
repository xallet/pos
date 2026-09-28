# Xallet Backend Architecture

> **xalletd** is the Xallet shell/node runtime. It runs as a device or remote `host` node
> with runtime capabilities, and serves as the control plane for the entire system.

---

## Table of Contents

1. [High-Level Overview](#high-level-overview)
2. [The Store: In-Memory Runtime State](#the-store-in-memory-runtime-state)
3. [Control Plane: SQLite-Backed Entity & Account Graph](#control-plane-sqlite-backed-entity--account-graph)
4. [Node Model: The Device Graph](#node-model-the-device-graph)
5. [Provider Model: Registry Loads](#provider-model-registry-loads)
   - [Manifest (Desired State)](#manifest-desired-state)
   - [State (Observed State)](#state-observed-state)
   - [Driver Kinds](#driver-kinds)
6. [Supervisor & Reconciler: The Control Loop](#supervisor--reconciler-the-control-loop)
7. [Pocket Controller: Container Item Lifecycle](#pocket-controller-container-item-lifecycle)
8. [How It All Fits Together](#how-it-all-fits-together)

---

## High-Level Overview

Xallet is a **wallet for digital life**: a control and command center for digital accounts,
provider identities, account data, services, and user-authorized actions.

The backend (`xalletd`) has two major responsibilities:

1. **Control Plane** — manages *who you are*, *what accounts you have*, *what they can do*,
   and *where events flow*. Backed by SQLite (`control.db`).
2. **Runtime** — manages *what is running* (processes, containers, VMs), *where it runs*,
   and *its health*. Backed by in-memory state with optional filesystem/SQLite persistence.

```
┌─────────────────────────────────────────────────────────────────┐
│                        xalletd (backend)                       │
│                                                                 │
│  ┌───────────────┐  ┌────────────────┐  ┌───────────────────┐  │
│  │   Control     │  │    Store       │  │   Supervisor      │  │
│  │   Plane       │  │ (in-memory     │  │ + Reconciler      │  │
│  │   (SQLite)    │◄─┤  state)        │  │ (control loop)    │  │
│  │               │  │                │  │                   │  │
│  │ • Entity      │  │ • Workload     │  │ • Start/Stop      │  │
│  │ • AccountLink │  │   states       │  │ • Health probe    │  │
│  │ • Grant       │  │ • Nodes        │  │ • Restart policy  │  │
│  │ • Route       │  │ • Applications │  │ • Reconcile       │  │
│  │ • Delivery    │  │ • Disks/Drives │  │                   │  │
│  │ • Audit       │  │ • Events       │  │                   │  │
│  └───────────────┘  └────────────────┘  └───────────────────┘  │
│         ▲                    │                    │              │
│         │                    │                    │              │
│  ┌──────┴──────┐             │             ┌──────┴──────┐      │
│  │   REST API  │             │             │  Container  │      │
│  │  (server.go)│             │             │  Engine     │      │
│  └─────────────┘             │             │  (docker/   │      │
│                               │             │   podman)   │      │
│  ┌─────────────┐             │             └─────────────┘      │
│  │  Frontend   │             │             ┌─────────────┐      │
│  │  Console    │             │             │  Process /  │      │
│  │  (desktop)  │             │             │  VM Manager │      │
│  └─────────────┘             │             └─────────────┘      │
└─────────────────────────────────────────────────────────────────┘
```

### Runtime vocabulary

The runtime uses one Pocket model with Manager-owned package setup plus
scheduled packages, containers, and virtualizers:

```text
Pocket = user-defined execution intent
  ├── Setup = managers and package inventory
  └── Item = scheduled component
        └── Load = live runtime realization
```

`PocketSpec` and `PocketItem` are the canonical desired-state types. The
`PocketController` resolves Items, selects an adapter, creates Loads, and
reconciles their observations. `LoadSpec` and `LoadObservation` keep provider
details behind a common runtime shape.

The old “application” term is no longer a public HTTP boundary. Composition
state is exposed through `/api/pockets` and `/api/loads`; provider-facing
fields such as a registry's `ServiceID` remain adapter vocabulary. Internally,
the saved record is a `PocketRuntimeRecord`, the controller is a
`PocketController`, and live instances are `Load`s.

Pocket intent has one runtime model but two accepted request representations:
the versioned YAML resource (`apiVersion`, `kind`, `metadata`, `spec`) for
portable authoring, and the existing flat JSON representation for clients.
`POST /api/pockets` and `PUT /api/pockets/{pocketId}` choose the form from the
request `Content-Type` (`application/yaml` or `application/json`) and normalize
both into the same `PocketInput`. YAML resource documentation and its optional
editor/CI schema live in
[Pockets and Runtime Interfaces](pockets-runtime-interfaces.md#pocket-yaml-resource).

---

## The Store: In-Memory Runtime State

**File:** `pkg/backend/internal/runtime/store.go`

`Store` is the in-memory runtime state. It is **not** the same as the control plane.

```go
type Store struct {
    host          HostKind           // desktop | web-extension | mobile
    catalog       Catalog            // loaded registry manifests
    mu            sync.RWMutex
    states        map[string]State           // workloadId → observed state
    manifests     map[string]Manifest        // workloadId → desired manifest
    events        []ChannelEvent             // inbound provider events
    nodes         map[string]NodeRecord      // nodeId → node metadata
    control       []ControlEvent             // node lifecycle events
    pocketRuntimes map[string]PocketRuntimeRecord // saved Pocket plans and Loads
    disks         map[string]DiskRecord      // attached disk images
    drives        map[string]DriveRecord     // drive mount state
    pairingTokens map[string]PairingToken    // device pairing tokens
    localIdentity *LocalNodeIdentity         // this node's keypair
    eventSeq      int64
    nodeSeq       int64
    syncSeq       int64
    statePath     string                     // persistence path
    snapshot      stateSnapshotStore         // fs / sqlite / memory backend
    controlPlane  *ControlPlane              // SQLite-backed entity graph
}
```

### Persistence

The Store supports three persistence backends via `XALLET_STATE_BACKEND`:

| Backend | Runtime state | Control plane | Notes |
|---------|--------------|---------------|-------|
| `fs` (default) | `state.json` on disk | `control.db` (SQLite) | Backward-compatible |
| `sqlite` | `runtime_state` table in `control.db` | same `control.db` | Single file, transactional |
| `memory` | in-RAM only | SQLite `:memory:` | ephemeral / tests |

---

## Control Plane: SQLite-Backed Entity & Account Graph

**File:** `pkg/backend/internal/runtime/controlplane.go` (1439 lines)
**Schema:** auto-migrated SQLite with WAL mode, foreign keys, and indexes

This is the **wallet identity and routing system**. It answers:
- Who is the user? (`Entity`)
- What provider accounts are linked? (`AccountLink`)
- Which nodes/devices can use them? (`AccountBinding`)
- What data/events are permitted? (`Grant`)
- Where do events go? (`Route` → `Delivery`)
- Did deliveries succeed? (`Delivery` status + retry)
- Full audit trail (`AuditEntry`)

### Entity

```go
type Entity struct {
    ID                string       // primary identity
    DisplayName       string       // human-readable name
    CoordinatorNodeID string       // authoritative node for this entity
    Status            EntityStatus // active | ...
    CreatedAt         time.Time
    UpdatedAt         time.Time
}
```

There is typically **one Entity** per xallet user. It is the root of the account graph.

### AccountLink

```go
type AccountLink struct {
    ID                string            // xallet-generated link id
    EntityID          string            // owner entity
    AdapterID         string            // which adapter (telegram, whatsapp, etc.)
    Provider          string            // provider name (telegram, google, etc.)
    ProviderAccountID string            // account id on the provider side
    Label             string            // user-facing label
    Status            AccountLinkStatus // pending | active | disabled
    Metadata          map[string]any    // provider-specific extras
    CreatedAt         time.Time
    UpdatedAt         time.Time
}

// Unique constraint: (entity_id, adapter_id, provider, provider_account_id)
```

An `AccountLink` is a **linked digital account**. Examples:
- Telegram account linked via the Telegram adapter
- Google account linked via OAuth
- WhatsApp account linked via the WhatsApp adapter

### AccountBinding

```go
type AccountBinding struct {
    ID                string               // binding id
    EntityID          string
    AccountLinkID     string               // which account link
    NodeID            string               // which device/node can use it
    AdapterID         string
    ProviderAccountID string
    SessionRef        string               // session identifier (e.g. WhatsApp session)
    Capabilities      []string             // what this binding can do
    Status            AccountBindingStatus // online | offline | degraded | disabled
    Priority          int                  // preference order
    Metadata          map[string]any
    LastSeen          time.Time
    CreatedAt         time.Time
    UpdatedAt         time.Time
}

// Unique constraint: (account_link_id, node_id, session_ref)
```

An `AccountBinding` ties an `AccountLink` to a **specific node** with a specific session.

- Your Telegram account linked to your **desktop node** (online, high priority)
- The same Telegram account linked to your **browser extension** (online, lower priority)
- The same Telegram account linked to your **phone** (offline, fallback)

Xallet routes events to the best available binding.

### Grant

```go
type Grant struct {
    ID            string         // grant id
    EntityID      string         // owner
    Name          string         // human-readable
    AccountLinkID string         // which linked account
    EventTypes    []string       // which event types are allowed
    AllowedFields []string       // field-level access control
    Approval      ApprovalPolicy // automatic | every-time
    Enabled       bool
    RevokedAt     *time.Time     // terminal when set
    CreatedAt     time.Time
    UpdatedAt     time.Time
}
```

Grants are **user-approved permissions**. They answer: *"This account link may receive
messages of type X, but only fields Y and Z."*

A user may temporarily disable and later re-enable a Grant. Revocation is a
terminal security decision: a revoked Grant cannot be updated, re-enabled, or
resurrected by peer replication. A new permission must be created instead.

### Route

```go
type Route struct {
    ID               string        // route id
    EntityID         string
    Name             string        // human-readable
    AccountLinkID    string        // source account
    EventType        string        // filter: only this event type
    GrantID          string        // required grant
    TargetCapability string        // e.g. browser.cdp, telegram.send
    TargetPlacement  NodePlacement // device | remote
    PreferredNodeID  string        // preferred destination node
    Enabled          bool
    CreatedAt        time.Time
    UpdatedAt        time.Time
}
```

Routes define **where events flow**. Example:
- Telegram messages from account link A → grant G → target capability `telegram.send`
  on the desktop node

### Delivery

```go
type Delivery struct {
    ID               string          // delivery id
    EntityID         string
    EventID          string          // source event
    ContentID        string          // canonical content id
    RouteID          string
    GrantID          string
    TargetCapability string
    SelectedNodeID   string          // chosen destination node
    EndpointID       string          // chosen endpoint on that node
    Status           DeliveryStatus  // pending_approval | queued | delivering | ...
    Envelope         json.RawMessage // encrypted/structured payload
    IdempotencyKey   string          // deduplication
    AttemptCount     int
    NextAttemptAt    *time.Time
    LastStatusCode   int
    LastError        string
    ApprovedAt       *time.Time
    RejectedAt       *time.Time
    DeliveredAt      *time.Time
    CreatedAt        time.Time
    UpdatedAt        time.Time
}
```

Deliveries are the **actual event transmissions**. The control plane worker:
1. Selects the best endpoint for the target capability
2. Sends the HTTP request
3. Records success/failure
4. Retries with exponential backoff on failure
5. Honors approval policies (some deliveries require user approval before sending)

### CanonicalEvent + EventObservation

```go
type CanonicalEvent struct {
    ContentID        string         // content-addressed id
    EntityID         string
    AccountLinkID    string
    Identity         map[string]any // normalized sender identity
    Event            ChannelEvent   // normalized event body
    IdentityStrength string         // how confident we are in identity
    FirstObservedAt  time.Time
}

// Observed at specific bindings/nodes:
type EventObservation struct {
    ContentID   string
    BindingID   string
    NodeID      string
    AdapterID   string
    PayloadCID  string
    Event       ChannelEvent
    ObservedAt  time.Time
}
```

Canonical events are the **normalized, content-addressed event log**. Multiple
observations of the same event (from different adapters/nodes) are linked by `ContentID`.

### AuditEntry

```go
type AuditEntry struct {
    ID         string
    EntityID   string
    Kind       string   // e.g. "account.link.created", "grant.updated"
    ResourceID string
    Details    map[string]any
    OccurredAt time.Time
}
```

Every control-plane mutation writes an audit entry. Full history, tamper-evident.

### Quarantine

Suspicious or malformed events are quarantined rather than rejected outright:
```go
type QuarantinedEvent struct {
    Event      ChannelEvent
    Reason     string
    CreatedAt  time.Time
    ResolvedAt *time.Time  // null until manually resolved
}
```

---

## Node Model: The Device Graph

**File:** `pkg/backend/internal/runtime/types.go` (NodeRecord, etc.)

Xallet is a **multi-node system**. A user's identity spans multiple devices and placements.

### HostKinds (device types)

| HostKind | Description |
|----------|-------------|
| `desktop` | macOS/Windows/Linux Computer placement; not a bundled GUI app |
| `web-extension` | Browser extension (hub) |
| `mobile` | iOS app (via share/keyboard extensions) |

### Node kinds and peer roles

| Node kind / peer role | Description |
|------|-------------|
| Host Node / `main` | The primary xalletd runtime; runs workloads and anchors the Entity. |
| Guest Node / `sync` | A guest xalletd runtime that synchronizes through its parent Node and can run authorized work. |
| `link` | Native, browser, mobile, or provider client peer attached to a Node. |

### NodePlacement

| Placement | Description |
|-----------|-------------|
| `device` | Local device (desktop, phone, browser) |
| `remote` | Cloud / remote host |

### NodeRecord

```go
type NodeRecord struct {
    NodeID       string         // stable unique id
    EntityID     string         // owning entity
    NodeKind     NodeKind       // host | guest for an anchoring runtime
    PeerRole     PeerRole       // main | sync | link
    ParentNodeID string         // gateway Node for guest and link peers
    Placement    NodePlacement  // device | remote
    Platform     string         // darwin | linux | windows | ios | ...
    Capabilities []string       // e.g. browser.cdp, telegram.send
    PublicKey    string         // for signed replication
    TrustLevel   NodeTrustLevel // untrusted | ...
    LastSeen     time.Time
    SyncCursor   string         // replication cursor
    RegisteredAt time.Time
    UpdatedAt    time.Time
}
```

Nodes are **paired** via `PairingToken` (one-time claim tokens) and authenticate
via ed25519 signatures on replication traffic.

---

## Provider Model: Registry Loads

**Files:** `types.go` (Manifest, State, Driver), `supervisor.go`, `reconciler.go`

Registry entries still use `Manifest`, `Driver`, and `State` internally because
they are provider definitions. They are adapter vocabulary, not the
user-facing execution model. User intent is a `PocketSpec` containing
`PocketItem`s; the supervisor materializes those declarations as `Load`s and
observes them through `LoadObservation`.

### Manifest (Desired State)

```go
type Manifest struct {
    ID           string                  // workloadId (stable, unique)
    ServiceID    string                  // service id (for routing lookups)
    Name         string                  // human-readable
    Version      string
    Summary      string
    Category     string
    Capabilities []string                // e.g. browserless.service, browser.cdp
    Features     []string
    Secrets      []Secret                // required/optional secrets
    Ports        []Port                  // declared ports
    Health       *HealthCheck            // health probe (URL or command)
    Restart      RestartPolicy           // on-failure | never, max attempts, backoff
    Hosts        map[HostKind]HostTarget // per-host configuration
}

// HostTarget selects the driver for a specific host kind:
type HostTarget struct {
    Enabled bool
    Notes   string
    Driver  *Driver   // ← this is where the "how" lives
}
```

Manifests are loaded from `infra/registry/services/*.xallet.yaml`. The `Driver` on each
`HostTarget` determines how the workload runs on that host.

### State (Observed State)

```go
type State struct {
    WorkloadID     string
    ServiceID      string
    Host           HostKind
    DesiredStatus  WorkloadStatus // stopped | starting | running | stopping | failed | unsupported
    Status         WorkloadStatus // what xalletd currently observes
    Message        string
    Logs           []string
    Process        *ProcessState         // if driver=process
    VirtualMachine *VirtualMachineState  // if driver=virtual-machine
    Health         HealthState
    Reconcile      ReconcileState        // restart counter + backoff
    UpdatedAt      time.Time
}
```

### Driver Kinds

| Driver | What it runs | Engine | Example |
|--------|-------------|--------|---------|
| `oci` | OCI container (Docker/Podman/Apple Container) | Container engine | Browserless, Ollama |
| `process` | Local native process | OS process manager | Node.js server, script |
| `virtual-machine` | Full VM | VZ / QEMU / Lima / UTM | Cloud VM, dev VM |
| `devcontainer` | Dev Container (devcontainer.json → OCI) | Container engine | Dev environments |
| `extension-spoke` | Browser extension spoke | Browser extension | Browser automation |
| `remote-control` | Proxy to remote target | HTTP/WebSocket | Cloud runtime target |
| `deploy-command` | Cloud deploy command | Provider CLI | Cloud Run, ECS, Lambda |
| `webcontainer` | WebContainer (in-browser) | Browser | StackBlitz-style |
| `nodepod` | Node Pod (browser extension runtime) | Browser extension | Browser-native runtime |

### Driver wiring

Each `HostTarget` has a `Driver` that specifies:

```go
type Driver struct {
    Kind          DriverKind
    Image         string            // for OCI / devcontainer
    PullPolicy    string            // always | never | if-not-present
    Platform      string            // e.g. linux/amd64
    Build         *ImageBuildSpec   // Dockerfile build
    Engine        EnginePlacement   // docker | podman | apple-container
    Endpoints     map[string]EndpointSpec
    Volumes       []VolumeSpec
    Secrets       map[string]SecretReference
    Networks      []string
    Resources     ResourceSpec
    User          string
    WorkingDir    string
    ReadOnly      bool
    Replicas      int
    Hypervisor    VMHypervisor      // for virtual-machine driver
    Disk          string             // attached disk name
    DevContainer  *DevContainerSpec  // for devcontainer driver
    // ... plus process, VM, and spoke-specific fields
}
```

---

## Supervisor & Reconciler: The Control Loop

**Files:** `supervisor.go`, `reconciler.go`

The `Supervisor` is the **brain** of xalletd. It owns the reconcile loop that continuously
drives observed state toward desired state.

### Key responsibilities

1. **Start/Stop/Restart workloads** — calls into the appropriate driver
2. **Health probing** — periodic HTTP/command probes, updates `State.Health`
3. **Restart policy enforcement** — exponential backoff, max attempts, circuit breaker
4. **Log streaming** — tails container/process logs into `State.Logs`
5. **Endpoint publishing** — advertises workload endpoints to the control plane
6. **Lifecycle hooks** — `initializeCommand` (pre-start, host-side) and `shutdownCommand` (post-stop, host-side)
7. **Disk attachment** — injects disk volumes + env hints into OCI workloads

### The reconcile loop

```
for {
    for each workload in Store:
        desired = workload.State.DesiredStatus
        actual  = workload.State.Status
        if desired == running && actual != running:
            startWorkload(workload)
        if desired == stopped && actual != stopped:
            stopWorkload(workload)
        probeHealth(workload)
    sleep(interval)
}
```

The reconciler also handles:
- **Orphan cleanup** — removes stale containers/processes from previous runs
- **Residual container sweep** — removes containers labelled `co.xallet.application=<id>`
  that hold ports before starting new ones
- **Ghost record tolerance** — if a recorded container was removed externally,
  treats it as clean rather than failing

---

## Pocket Controller: Container Item Lifecycle

**Files:** `application_controller.go`, `engine_runtime.go`, `oci_load.go`

For OCI and devcontainer Items, the `PocketController` manages the container
Load lifecycle. The controller is the container-oriented implementation of the
broader Pocket reconciler; packages and virtualizers use their corresponding
runtime adapters through the same Item → Load model. Manager package setup is
reconciled before Items and has inventory state rather than Loads.

### PocketSpec and PocketItem

```go
type PocketSpec struct {
    Name      string
    Items     map[string]PocketItem
    Volumes   map[string]PocketVolumeSpec
    Networks  map[string]NetworkSpec
    Extension PocketExtension
}

type PocketItem struct {
    ID               string
    Kind             PocketItemKind // package | container | virtualizer
    Source           string
    Runner           string
    DesiredStatus    string
    Image            string
    Build            *ImageBuildSpec
    PullPolicy       string
    Platform         string
    Replicas         int
    Command          []string
    Environment      map[string]string
    Secrets           map[string]SecretReference
    Volumes          []VolumeSpec
    Mounts           []PocketVolumeMount
    Networks         []string
    Resources        ResourceSpec
    Devices          []DeviceSpec
    Health           *ContainerHealthSpec
    User             string
    WorkingDir       string
    ReadOnly         bool
    Init             bool
    Privileged       bool
    CapAdd           []string
    SecurityOpt      []string
    RunArgs          []string
    PreStartCommands  []string   // onCreateCommand (devcontainer)
    PostStartCommands []string   // features + postCreate + postStart (devcontainer)
    Extension        PocketItemExtension
}
```

`PocketSpec` is the user-defined execution intent. Each `PocketItem` is a
declared component. When the controller reconciles the Pocket, each Item can
produce one or more live `Load` records. Container-specific fields remain on
`PocketItem` because the container adapter needs them; packages and virtualizers
use the provider-neutral fields. Manager package setup belongs to the Pocket's
separate setup state and never creates a Load.

### EngineRuntime

`engine_runtime.go` provides `ContainerEngine`, an abstraction over:
- `docker` CLI (Docker Desktop / OrbStack / Colima)
- `podman` CLI
- `apple-container` CLI

Operations: `Pull`, `Build`, `Create`, `Start`, `Stop`, `Remove`, `Logs`, `Inspect`, `Exec`,
`Stats`, `Events`, `PruneImages`, `PruneVolumes`, `Login`.

This is what lets Xallet run the same container Item on Docker, Podman, or Apple Container
without changing the manifest.

---

## How It All Fits Together

### Startup flow

```
xalletd main()
  │
  ├─► Load registry/*.xallet.yaml → Catalog
  │
  ├─► NewStore(host, catalog) → in-memory state
  │
  ├─► OpenControlPlane(statePath, store) → SQLite control.db
  │     └─► migrate() → create tables if needed
  │
  ├─► NewSupervisor(root, host, store, runner)
  │     └─► SetOCIRuntime(engines, controller)
  │
  └─► Start HTTP server (server.go)
        ├─► /api/loads       → Supervisor
        ├─► /api/entity     → ControlPlane
        ├─► /api/account-links → ControlPlane
        ├─► ...
        └─► /.well-known/xallet-node → discovery
```

### Starting a registry Load (e.g. Browserless)

```
POST /api/loads/{id}/start
  │
  ▼
Supervisor.Start()
  │
  ├─► ResetRestart(workload.ID)          ← clears stale restart counter
  │
  ├─► runInitializeCommands()            ← host-side lifecycle hooks
  │     └─► sh -c "..." from supervisor.root
  │
  ├─► resolveManagedPocketSpec()         ← resolve manifest → PocketSpec
  │     ├─► OCI driver        → ociPocketSpec()
  │     ├─► DevContainer driver → ResolveDevContainerPocketSpecWithRunner()
  │     │     └─► resolve OCI features through selected Manager (pull + Exec file reads)
  │     └─► Process driver    → process spec
  │
  ├─► Inject disk volumes + env
  │
  ▼
PocketController.Up(workload.ID, spec)
  │
  ├─► cleanupResidualContainers()        ← sweep orphaned containers
  ├─► cleanupLoads()                      ← remove stale Load records
  ├─► PocketPlanner.Plan(spec)            ← compute desired Item/Load state
  ├─► Apply(spec)                         ← create/start containers
  │     ├─► engine.Pull(image)
  │     ├─► engine.Create(instanceSpec)
  │     ├─► engine.Start(instance)
  │     └─► create networks, volumes
  │
  └─► Publish endpoints to control plane
```

### Event flow

```
Provider event (e.g. Telegram message)
  │
  ▼
Adapter (browser extension / iOS / desktop)
  │
  ▼
POST /api/events  →  ControlPlane.RouteEvent()
  │
  ├─► Normalize → ChannelEvent
  ├─► Lookup AccountLink + Grant + Route
  ├─► Quarantine if identity is weak
  ├─► Create CanonicalEvent
  ├─► Build Deliveries
  │     └─► Select endpoint (by capability, placement, trust)
  │
  ▼
Delivery worker (background goroutine)
  │
  ├─► Send to endpoint
  ├─► Record success/failure
  └─► Retry with backoff
```

### Multi-node sync

```
Node A (desktop, host)
  │
  ├─► ControlPlane.StartWorker()
  │     ├─► deliveryNext()      — process queued deliveries
  │     └─► replicationWorker() — push control events to peers
  │
  ▼
Node B (browser extension, link)
  │
  ├─► POST /api/replication/pull?nodeId=A&after=cursor
  ├─► Verify signature (ed25519)
  └─► IngestReplication(batch)
        └─► apply ControlEvents (node registered, entity updates, etc.)
```

---

## Summary

| Concern | Backend | Persistence | API |
|---------|---------|-------------|-----|
| Entity / Account / Grant / Route / Delivery / Audit | Control Plane | SQLite (`control.db`) | `/api/entity`, `/api/account-links`, `/api/grants`, `/api/routes`, `/api/deliveries`, `/api/audit` |
| Registry Load desired state | Store (in-memory) | fs/sqlite/memory | `/api/loads` |
| Registry Load observed state | Store (in-memory) | fs/sqlite/memory | `/api/loads` |
| Node graph | Store + Control Plane | SQLite | `/api/nodes`, `/api/hosts` |
| Container Item runtime | PocketController | engine CLIs | (internal) |
| Process runtime | Supervisor | OS process table | (internal) |
| VM runtime | VirtualMachineManager | disk images | (internal) |
| Event routing | ControlPlane worker | SQLite | `/api/events` |
| Replication | ControlPlane worker | SQLite | `/api/replication/*` |

---

*This document reflects the state of the codebase as of the latest commit on `main`.*

---

## Xallet Is a Personal Kubernetes

Xallet borrows the declarative control-loop pattern from Kubernetes but applies it
to a single user's digital identity and services rather than a cluster of machines.

| Kubernetes concept | Xallet equivalent | Implementation |
|--------------------|-------------------|----------------|
| Cluster | Entity | `Entity` + `ControlPlane` (SQLite `control.db`) |
| Node | Node | `NodeRecord` in Store + control plane `graph_nodes` |
| Pod | Pocket / Load | `PocketSpec` + `LoadObservation` |
| Service | Capability | `Capabilities []string` on Manifest + `NodeEndpoint` |
| Deployment / Manifest | Manifest | `infra/registry/services/*.xallet.yaml` loaded into `Catalog` |
| Controller / Reconcile | Supervisor + Reconciler | `supervisor.go`, `reconciler.go` |
| Ingress | Route | `Route` + `Delivery` + delivery worker in `controlplane.go` |
| ConfigMap | Environment + Secrets | `Environment`, `SensitiveEnvironment`, `Secrets` on `Driver` / `PocketItem` |
| PersistentVolume | Disk / Volume | `DiskRecord`, `DriveRecord`, `VolumeSpec` |
| ServiceAccount / RBAC | Grant | `Grant` with `AllowedFields`, `Approval` policy |
| Endpoint | NodeEndpoint | `NodeEndpoint` table in control plane |
| Namespace | Entity scope | All control plane tables scoped by `entity_id` |
| Label selector | Capability + placement | `TargetCapability`, `TargetPlacement`, `PreferredNodeID` on `Route` |
| Scheduler | Supervisor placement | `HostTarget` per `HostKind`, `NodePlacement` on routes |
| kubelet | PocketController | `application_controller.go` — reconciles Items into container/package/virtualizer Loads |
| CRI (container runtime) | ContainerEngine | `engine_runtime.go` — Docker / Podman / Apple Container abstraction |
| API server | REST API | `server.go` — `/api/pockets`, `/api/loads`, `/api/entity`, `/api/account-links`, etc. |
| etcd | Store + ControlPlane | `Store` (in-memory + snapshot) + `ControlPlane` (SQLite) |
| Operator | Adapter | Provider-specific adapters (Telegram, WhatsApp, browser, etc.) |
| CRD | Manifest extension | `Extension` fields, `Customizations`, `DevContainerSpec` |

### Where the analogy breaks

Kubernetes assumes a **cluster of homogeneous machines** running containers. Xallet
assumes a **heterogeneous set of personal devices** running whatever runtime makes
sense — containers on a desktop, browser spokes in a browser extension, app extensions
on iOS, cloud functions for always-on workloads.

Kubernetes has no native concept of **account identity**, **provider adapters**, **event
routing with approvals**, or **multi-device session affinity**. Those are Xallet-specific
concerns because the domain is *digital life* rather than *compute infrastructure*.

### Why the analogy matters

It gives you a mental model for how xallet works:

- **Declarative first** — manifests describe desired state; the system reconciles
- **Separation of concerns** — identity/routing (control plane) is separate from runtime (supervisor)
- **Extensible** — new drivers, adapters, and capabilities are pluggable
- **Observable** — state, health, logs, audit, and delivery status are all queryable
- **Multi-tenant by identity** — each entity is an isolated namespace with its own graph
