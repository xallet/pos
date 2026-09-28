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
any GUI client being installed. Backend work takes priority in this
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

Optional Link clients are not prerequisites for any of these behaviors. They
are presentation or capability surfaces over the headless contracts.

The composable HTTP boundary is now enforced across the runtime/data-plane
surfaces. Entity, account-link, grant, route, delivery, quarantine, audit,
event, node, pairing, replication, sync, ingress configuration, Link commands,
Pocket actions, Load placement/actions, and Guest Computer management run
through independently selectable Interface Packages. Core transport entrypoints
remain deliberately outside that surface: health/discovery, peer gateway,
entity ingress proxy, and signed peer protocol callbacks.
Host-load observation, Pocket and Load collection/command/exec/detail/status,
Load logs/desired-state, container-engine inventory and operation, Worker handoff, and managed
Volume/snapshot, virtual-disk/provider-drive, and display routes now have typed
Interface Package facades; their provider and kernel mechanics remain unchanged
until the remaining surfaces have equivalent contract coverage.
Load placement, candidate, observation, failover-assessment, replica-read,
Pocket route-lease projections, placement mutations, scaling, placement logs,
Worker execution/handoff, VM snapshot actions, scoped authorization, and
signed remote log ingestion are typed. The process-backed `xallet-api-v1`
Interface Package now calls named host facade methods over private IPC; the
remaining work is release hardening and deeper runtime capability coverage,
not HTTP ownership in the kernel.

The process-backed HTTP Interface is now complete for V1: requests cross a
typed `xallet.interface.v1` payload through the existing supervised Package
IPC transport, with credentials stripped and response sizes bounded. The
selected `xallet.io/api-v1` Package calls back through named facade methods on
a private host IPC endpoint; xalletd still owns the public listener,
authentication, CORS, audit, and lifecycle. The built-in V1 interface remains
the fallback when its external artifact is not installed.

The repository also ships `pkg/backend/cmd/xallet`, a thin headless `/v1` client.
It establishes or inspects Entity ownership, observes Computers and Package
graphs, submits Pocket JSON or YAML, requests Load/Pocket actions, and follows
durable Operations without accessing the control-plane database or Package IPC.
Build it at `dist/<os>-<arch>/xallet` with `npm run build:cli`.

## Optional Client Scope

Xallet does not ship an official desktop application. Independent native,
browser, or mobile clients may use the SDKs and headless contracts for:

- first-run Entity/Profile setup and recovery-kit presentation;
- passkey enrollment and approval prompts;
- a product view of Computers, Packages, Workers, Containers, Packets,
  Pockets, Loads, Operations, and Activity;
- clear actions such as “Prepare Python” or “Start Pocket,” without exposing
  Manager IDs, adapter names, route leases, or provider-native details;
- live Operation progress and blocked/requires-approval explanations;
- native background-peer lifecycle and reconnect behavior;
- preserving selected runtime settings, including `XALLET_IPC_ROOT`, when
  generating or updating platform service configuration; and
- generated v1 client types and contract tests against the standalone API.

An optional client must not duplicate reconciliation, package installation, process
supervision, secrets, or placement logic. Those remain owned by `xalletd` and
the selected standalone Packages.

Headless installation now has the shared `runtimeinstall` SDK and backend-owned
`xallet service install`, `upgrade`, `status`, `start`, `stop`, and `uninstall`
commands, alongside offline `render`, `prepare`, and `register`. Installation
copies `xalletd`, registry files, and reusable Package drivers into a stable
per-user Backend directory; State and IPC roots remain separate and uninstall
preserves State. Registration uses macOS user LaunchAgents, Linux user systemd
units, or Windows least-privilege logon tasks. Existing registrations are not
silently replaced or adopted. `cleanup-legacy` and `--replace-legacy` are the
explicit paths for the old `com.xallet.runtime` development registration.
Registration success does not prove daemon readiness; `service status` reports
supervisor state and `/healthz` independently. Native Linux/Windows execution
and Windows ACL validation remain verification work. The desktop's separate
service generators, bundled daemon, and automatic bootstrap paths have been
removed; it is connection-only. See [Runtime Installation](../xallet-runtime-installation.md).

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

Computer monitoring also reports stable, privacy-safe observer warnings. A
selected Package observer failure degrades the Computer snapshot and names the
missing observation area without exposing provider diagnostics, commands,
paths, process data, or credentials.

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

HTTP remains the authoritative interface. The shipped `xallet` CLI is a thin
client over these APIs. Its current product commands include:

```text
xallet status
xallet computers list
xallet packages list
xallet pockets apply <file>
xallet pockets start <id>
xallet pockets stop <id>
xallet loads list
xallet operations show <id>
xallet operations wait <id> --timeout 5m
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
is release hardening for the headless path, followed by the remaining local
application runtime and cross-host control-plane depth.

Headless release hardening now includes live Interface router replacement and
restoration, authentication for custom external prefixes, pre-activation prefix
validation, and bounded Package invocation draining on stop. New invocations
are rejected during draining; a drain timeout preserves the process and reopens
admission. Replacement is not yet a zero-interruption rollout, and a multi-Package
composition change now uses a durable prepared/durable transition marker: a
restart discards a pre-persistence transition or retains a fully persisted
selection without inferring desired state from live Package processes. Runtime
rollback remains bounded and explicit when a Package cannot be restored.

Verification on 2026-09-07:

- The full Go backend suite passed, as did the Package-boundary checker and
  shared runtime TypeScript compilation.
- All 29 registry-referenced Go Package drivers built on macOS arm64.
- The canonical daemon command built for macOS arm64, Linux amd64, and Windows
  amd64. Linux and Windows results are cross-compilation, not native runtime tests.
- An isolated filesystem-backed macOS daemon started with the external V1
  Interface Package. The CLI reported unowned observe mode; OpenAPI 3.1,
  Computer listing, and recorded Interface readiness returned successfully.
  Restart preserved the same Computer identity without establishing an Entity.
- The smoke daemon was stopped afterward. This check did not exercise owned
  Pocket execution, native Windows/Linux services, or signed release installation.

The build helper now targets `pkg/backend/cmd/xalletd`. The stale duplicate
`pkg/backend/xalletd` entrypoint was removed after it was found to omit composition,
database-migration Worker, and Interface-facade startup wiring.

Follow-up headless verification on 2026-09-07:

- Package drivers and their registry paths now use root `dist/packages`; all
  29 drivers rebuilt successfully there. The Package build helper is no longer
  accidentally excluded by the repository's `/bin/*` ignore rule.
- Two filesystem-backed macOS daemons ran simultaneously from one temporary
  installation with distinct data roots. Both reported unowned observe mode,
  distinct Computer identities, ready external V1 Packages, and OpenAPI 3.1.
  Both were stopped cleanly afterward; no Entity or Pocket was created.
- Package and Interface-facade sockets now belong to each instance's data root.
  Focused tests cover stale facade socket recovery and preservation of live
  listeners and unrelated files. Long durable-state paths are supported with
  an explicit short `XALLET_IPC_ROOT`; automatic short-directory selection is
  not implemented. A socket/state separation integration test passes.
- The runtime/daemon regression suite passed after the build-path migration.
  Subsequent Windows executable-suffix tests and the Windows daemon cross-build
  passed; this still does not establish native Windows runtime correctness.
- Headless permission commands now expose inspection, approval decisions, and
  standing-permission lifecycle through the existing V1 API. HTTP integration
  tests cover unauthorized mutation rejection, observable Operations, terminal
  revocation, and approval/rejection of a pending remote action. An approved
  request remains bound to its original action; these tests exercise control
  admission, not execution on a real remote host.
