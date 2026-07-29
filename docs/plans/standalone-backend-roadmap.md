# Standalone Xallet Backend Roadmap

Status: active implementation  
Owner: `xalletd`

## Objective

`xalletd` must be useful as a headless Xallet host without Wails, React, or any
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
`PUT /api/workloads/{id}/desired`. It persists `running` or `stopped`, wakes
the reconciler, and returns before engine convergence is required. Status and
logs expose the observed result.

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

Status: in progress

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

Remaining in this milestone:

- per-service health inspection for multi-service application instances;
- startup deadline and health-condition configuration beyond the current
  failure threshold;
- bounded parallel probing for large workload catalogs; and
- structured application-instance health in addition to workload health.

### Milestone 3: Standalone nearby sharing

Move nearby sharing behind `xalletd` APIs so the Wails application becomes one
client rather than the owner of the feature.

Deliverables:

- start, inspect, and close nearby sessions through authenticated APIs;
- approve or reject peers;
- offer and receive files;
- publish the nearby capability in node discovery only when available;
- enforce file, session, peer, address, and expiry limits; and
- persist safe transfer receipts without persisting bootstrap secrets.

Acceptance:

- two headless clients can complete a file transfer through `xalletd`;
- the desktop UI can migrate to the same API; and
- non-loopback administration remains protected by the admin token.

### Milestone 4: Complete local application runtime

Implement the remaining Managed OCI Application host primitives described in
`docs/plans/federated-compose.md`.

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

Extend application placement from one host's engines to the entity node graph.

Deliverables:

- publish host engine inventory and workload capacity;
- match service requirements to trusted host nodes;
- produce a deterministic cross-host placement plan;
- send signed, idempotent workload commands to selected hosts;
- track per-host leases, rollout state, and failure recovery; and
- route application endpoints across hosts through explicit grants.

Acceptance:

- one application can place services across trusted device and remote hosts;
- coordinator failover does not duplicate instances; and
- every placement and lifecycle mutation is auditable.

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
xallet nearby start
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

Milestone 1 is complete. Milestone 2 now provides desired-versus-observed
reconciliation for managed processes and OCI workloads. Registry workloads
share the application controller used by multi-service applications, including
engine placement, inspection, repair, logs, published ports, and volumes. The
next slice adds startup deadlines and richer per-instance health.
