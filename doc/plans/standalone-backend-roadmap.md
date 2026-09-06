# Standalone Xallet Backend Roadmap

Status: active implementation  
Owner: `xalletd`

## Objective

`xalletd` must be useful as a headless Xallet host without React or any
other UI. Operators and other Xallet nodes should be able to use the same HTTP
control plane to configure the wallet, supervise local capabilities, exchange
events, approve deliveries, and inspect runtime state.

The backend already provides the durable entity router, node identity and
pairing, signed replication, workload registry, and managed Docker, Podman, and
Apple Container application lifecycle. This roadmap
closes the remaining operational gaps.

## Product Boundary

The standalone backend owns:

- durable entity, account, grant, route, delivery, and audit state;
- node identity, pairing, discovery, and replication;
- workload and application desired state;
- local process and container lifecycle;
- host-local secrets and provider-session references;
- health, recovery, logs, and operator-facing HTTP APIs; and
- placement decisions and remote-runner coordination.

Provider-specific authentication and protocol behavior remain replaceable
adapters. Docker, Podman, Apple Container, Ollama, provider credentials, and
similar tools are runtime dependencies, not code that should be copied into
`xalletd`.

## Headless-First Priority

The current implementation phase is backend-only. A stable headless
`xalletd` must be usable through its HTTP and Package IPC/RPC contracts without
the desktop application being installed. Backend work takes priority in this
order:

1. establish Entity, Profile, Identity, Main/Sync Node, and Peer state;
2. observe the target Computer's Packages, Workers, Containers, and Packets;
3. expose deterministic capability and health state;
4. reconcile Pocket intent into approved provisioning Operations and Loads;
5. persist approvals, operations, placements, events, and audit records across
   restarts; and
6. exercise the same flows through standalone HTTP and integration tests on
   macOS, Linux, and Windows.

The Host-policy loop is implemented for typed process, filesystem, network,
display, and peripheral intent. Kernel admission issues a scoped authorization
context, the Host Capability Broker independently allows or denies the exact
native action, and the consuming Package validates its short-lived permit
immediately before touching the OS. Process permits reject unavailable,
elevated Unix, and implicit Windows shell executables; filesystem-root
mutation, wildcard outbound connections, privileged listeners, and broad
peripheral scopes are also denied. The broker now selects and the native
process Packages consume platform containment where it is available
(sandbox-exec, bubblewrap, or Windows Job Objects); the Linux bubblewrap
mount/namespace invocation is probed before it is advertised; unavailable
containment is reported as admission-only rather than hidden. Network health probes remain
bound to the authorized scheme, host, and port across redirects, and the
filesystem volume Package rechecks canonical path components before mutation.

The remaining Host-integration depth is complete OS policy enforcement beyond
process containment: macOS Endpoint Security, Linux Landlock/seccomp/cgroup
policy, and Windows restricted-token plus filesystem/network enforcement.

The desktop client is not a prerequisite for any of these behaviors. It is a
Link peer and presentation layer over the headless contracts.

The composable HTTP boundary is also being enforced incrementally. Entity,
account-link, grant, route, delivery, quarantine, audit, event, node,
pairing, replication, sync, ingress configuration, and Link command surfaces
now run through independently selectable Interface Packages. The remaining
legacy routes are the larger runtime/data-plane surfaces: mutating Pocket Item
actions, remaining Load logs/desired/placement operations, and Guest Node
management. Single-node detail, Pocket-scoped route leases, and the stable
Load detail/action paths now run through typed Interface Package dispatchers;
the remaining fallback handlers are retained only for provider-specific
operations that have not yet received equivalent contracts.
Host-load observation, Pocket and Load collection/command/exec/detail/status,
Load logs/desired-state, container-engine inventory and operation, Worker handoff, and managed
Volume/snapshot, virtual-disk/provider-drive, and display routes now have typed
Interface Package facades; their provider and kernel mechanics remain unchanged
until the remaining surfaces have equivalent contract coverage.
Load placement, candidate, observation, failover-assessment, replica-read, and
Pocket route-lease projections are also typed; placement mutations, scaling,
remote log ingestion, and Guest Node management remain in the legacy fallback
surface pending their operation-specific contracts.

The repository also ships `backend/cmd/xallet`, a thin headless `/v1` client.
It establishes or inspects Entity ownership, observes Computers and Package
graphs, submits Pocket JSON, requests Load/Pocket actions, and follows durable
Operations without accessing the control-plane database or Package IPC. Build
it at `dist/<os>-<arch>/xallet` with `npm run build:cli`.

## Deferred Desktop Client Scope

The desktop application can be improved after the headless backend is stable.
Its work is intentionally client-facing:

- first-run Entity/Profile setup and recovery-kit presentation;
- passkey enrollment and approval prompts;
- a product view of Computers, Packages, Workers, Containers, Packets,
  Pockets, Loads, Operations, and Activity;
- clear actions such as “Prepare Python” or “Start Pocket,” without exposing
  Manager IDs, adapter names, route leases, or provider-native details;
- live Operation progress and blocked/requires-approval explanations;
- menu-bar/background-peer lifecycle and reconnect behavior; and
- generated v1 client types and contract tests against the standalone API.

The desktop must not duplicate reconciliation, package installation, process
supervision, secrets, or placement logic. Those remain owned by `xalletd` and
the selected standalone Packages.

## Cluster Control Model

`xalletd` is the container control plane, not a wrapper around operator-run
container commands. Its behavior is intentionally cluster-like:

1. clients submit workload or application desired state;
2. the planner selects an eligible engine for each service;
3. the controller creates or removes OCI instances;
4. observers inspect engine-native state and health; and
5. reconcilers continuously converge observed state back to desired state.

Desired state survives client exit and daemon restart. Desktop, CLI, mobile,
and remote clients are control-plane clients only; none of them should take
ownership of OCI process lifecycle.

The canonical workload mutation is
`PUT /api/workloads/{workloadId}/desired`, where `workloadId` is the
server-created UUID rather than the YAML service `id`. It persists `running`
or `stopped`, wakes the reconciler, and returns before engine convergence is
required. Status and logs expose the observed result.

## Delivery Order

### Milestone 1: Managed local processes

Status: implemented

Replace blocking `process` runner execution with a real managed-process
lifecycle.

Deliverables:

- start long-running processes without blocking the HTTP request;
- record PID, command identity, start time, and exit information;
- inherit the host environment and apply manifest environment overrides;
- capture stdout and stderr in workload logs;
- stop the process and its child process group with a bounded graceful timeout;
- force termination after the timeout;
- make start and stop idempotent;
- detect unexpected exits and mark the workload failed;
- persist workload process state; and
- reconcile persisted process state when `xalletd` restarts.

Acceptance:

- `POST /api/workloads/{id}/start` returns after the child has spawned;
- `POST /api/workloads/{id}/stop` terminates the managed process;
- a second start does not create a duplicate process;
- an unexpected exit becomes visible through status and logs; and
- unit tests cover start, stop, duplicate start, exit, and persisted recovery.

### Milestone 2: Health and reconciliation

Status: implemented

Turn runtime status from an action result into observed state.

Deliverables:

- HTTP and command health probes from registry manifests;
- startup readiness deadlines;
- periodic liveness checks with bounded concurrency;
- configurable restart policies and backoff;
- reconciliation of desired versus observed process and managed OCI container
  state; and
- structured status containing readiness, health, attempts, and last failure.

Acceptance:

- `running` means the workload is alive and, when configured, healthy;
- stale state is corrected after daemon or engine restart; and
- recovery never creates duplicate provider sessions or deliveries.

Implemented in the current slice:

- persisted workload desired state alongside observed status;
- HTTP and argument-vector command health probes;
- `starting`, `healthy`, `unhealthy`, and `not-configured` health state with
  consecutive success and failure counters;
- configurable `never`, `on-failure`, and `always` restart modes;
- bounded exponential restart backoff and attempt limits;
- continuous managed-process liveness and health reconciliation;
- direct OCI instance inspection through the selected Docker, Podman, or Apple
  Container adapter;
- automatic repair of missing or stopped managed OCI containers;
- cancellation-aware background reconciliation in standalone and embedded
  `xalletd`; and
- graceful standalone HTTP shutdown.

Completed in the current slice:

- bounded concurrent reconciliation for independent runtime Loads, with a
  four-Load worker limit and cancellation-aware shutdown; and
- startup readiness enforcement for Pocket Items, including configured
  `service_started`/`service_healthy` conditions and per-Item deadlines before
  a Pocket is reported as running; and
- aggregate Pocket health in the v1 projection, with ready, degraded, and
  failed Item counts plus the underlying per-Item detail available to a
  headless client.

### Milestone 3: Client-owned nearby capability routing

Keep nearby discovery and byte transfer in link-node clients while making the
capability routable through Xallet's existing node control plane.

Deliverables:

- clients publish `nearby.file.send` and `nearby.file.receive` endpoints only
  while their platform transport is available;
- grants and approvals authorize transfer intents;
- routes select an eligible trusted Link peer;
- clients enforce file, session, peer, address, and expiry limits; and
- Xallet persists only safe intent/status metadata and audit records, never
  file bytes or bootstrap secrets.

Acceptance:

- two clients can complete a direct transfer after Xallet authorizes and routes
  the intent;
- disabling the client capability removes it from endpoint selection; and
- `xalletd` does not open a nearby listener or read transferred file contents.

### Milestone 4: Complete local application runtime

Implement the remaining Managed OCI Application host primitives described in
`doc/plans/federated-compose.md`.

Deliverables:

- endpoint publication and host-side ingress;
- stable application DNS;
- engine-local volumes and preparation;
- secret injection without placing secret values in plans or logs;
- health-condition dependency waiting;
- Docker, Podman, and Apple Container state inspection;
- restart reconciliation and orphan cleanup; and
- explicit reporting of unsupported engine features.

Acceptance:

- a multi-service application can be planned, started, reached, inspected,
  restarted, and removed without a UI; and
- engine differences remain explicit in the plan and audit trail.

### Milestone 5: Executable remote and deploy runners

Turn cloud/deploy manifest targets into controlled operations.

Deliverables:

- a runner interface for deploy, inspect, logs, update, and remove;
- deployment records with target, revision, status, and audit history;
- secret references and preflight validation;
- idempotency keys and resumable operations;
- generic `deploy-command` support before provider-specific drivers; and
- callback or polling reconciliation for long-running deployments.

Acceptance:

- a supported deploy manifest can execute from the headless API;
- retries do not create duplicate remote resources; and
- unsupported targets fail during planning, not after partial deployment.

### Milestone 6: Cross-host placement

Status: in progress

Extend application placement from one host's engines to the entity node graph.

Deliverables:

- publish host engine inventory and workload capacity;
- match service requirements to trusted Main or Sync peers;
- produce a deterministic cross-host placement plan;
- send signed, idempotent workload commands to selected hosts;
- track per-host leases, rollout state, and failure recovery; and
- route application endpoints across hosts through explicit grants.

Acceptance:

- one application can place services across trusted device and remote hosts;
- coordinator failover does not duplicate instances; and
- every placement and lifecycle mutation is auditable.

Implemented in the current slice:

- replicated per-host OCI engine inventories with freshness filtering;
- deterministic selection of a trusted compatible host and engine;
- durable, revisioned workload placement records;
- signed, coordinator-aware, idempotent remote start/stop commands;
- target-side UUID registration and normal desired-state reconciliation; and
- runtime endpoint capability publication for remote dispatch;
- service/action/target-scoped workload grants and coordinator approvals;
- replicated observed workload health and approved remote log reads;
- lifecycle-safe cross-host replica scale-down, including signed remote stop
  dispatch and approval continuation;
- renewable workload leases and stale-host failover planning;
- distinct-UUID cross-host replica sets; and
- health-aware entity ingress with operator-provided TLS certificates.

Remaining in this milestone:

- additional rollout scheduling policy such as percentage budgets and
  provider-aware parallelism (integer `maxSurge`/`maxUnavailable` batches are
  implemented and are the safe default);
- automatic ACME certificate provisioning and entity DNS through separately
  installed Organizer Packages; the ownership boundary is documented in
  `doc/ingress-provider-boundary.md`; and
- remote removal is already represented by signed remote `stop` (which cleans
  the runtime while preserving the declarative Load); remote `exec` now uses
  the same signed placement and approval boundary as logs.

Stateful volume movement is implemented as an explicit safety-first workflow:
the source exports a stopped `transferable-local` snapshot, a trusted Link
peer transfers it, the target verifies and restores it into an empty local
volume, and an operator then submits the signed placement move. Automatic
live-volume migration and automatic failover remain intentionally unsupported.

## Operator Surface

HTTP remains the authoritative interface. A future `xallet` CLI should be a
thin client over these APIs and should cover:

```text
xallet status
xallet workload list
xallet workload start <id>
xallet workload stop <id>
xallet workload logs <id>
xallet application plan <file>
xallet application up <id>
xallet application down <id>
xallet delivery approve <id>
```

The CLI must not introduce behavior that is unavailable to other API clients.

## Safety Rules

- Never log secret values or persist them in application plans.
- Never execute shell strings for process runners; use a binary and argument
  vector.
- Stop the process group owned by Xallet, not an unverified arbitrary PID.
- Do not silently approximate unsupported networking, volume, or isolation
  behavior.
- Keep delivery and deployment operations idempotent.
- Require explicit trust, grants, and capability matching for remote execution.
- Preserve audit history by disabling configuration rather than deleting it.

## Current Implementation Slice

Milestones 1 and 2 are complete. The backend now provides
desired-versus-observed reconciliation for managed processes and OCI
workloads, startup readiness enforcement, bounded health inspection, repair,
and aggregate Pocket health. Registry workloads share the application
controller used by multi-service Pockets, including engine placement,
inspection, repair, logs, published ports, and volumes. The next backend slice
is the remaining local application runtime and cross-host control-plane depth.
