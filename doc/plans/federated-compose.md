# Managed OCI Applications for Xallet

Status: active implementation
Former working name: Federated Compose
Owner: `xalletd`

## Implementation Status

The control-plane foundation is implemented:

- Docker, Podman, and Apple Container capability probes;
- `GET /api/engines` and `POST /api/engines/probe`;
- strict application parsing and JSON Schema validation;
- deterministic `pin`, `prefer`, `avoid`, capability, and platform placement;
- `POST /api/applications/plan` for read-only planning;
- persisted application plans through `GET|POST /api/applications` and
  `GET /api/applications/{id}`; and
- structured Docker, Podman, and Apple Container lifecycle adapters;
- persisted application/instance lifecycle state;
- dependency-ordered startup and reverse-order shutdown;
- rollback when a service fails during pull, create, or start;
- direct image builds, published host ports, and named/bind volume mounts;
- top-level logical volumes with generated runtime UUIDs, access policies,
  attachment inventory, usage reporting, and lifecycle cleanup;
- desired-versus-observed inspection and repair for registry OCI workloads;
- `POST /api/applications/{id}/up` and
  `POST /api/applications/{id}/down`;
- `GET /api/applications/{id}/instances` and
  `GET /api/applications/{id}/logs/{serviceId}`; and
- a three-engine example at `examples/federated-compose.xallet.yaml`.

The Xallet host gateway is implemented for Docker and Podman HTTP, WebSocket,
and TCP traffic. Networks opt in with `scope: xallet`; application start
allocates a listener and loopback-only backend ports, persists resolved `.xt`
routes, injects `XALLET_SERVICE_<SERVICE>_<ENDPOINT>_URL`, and forwards across
healthy reachable replicas. Application-only routes enforce a local/private
source boundary and gateway connection outcomes enter the durable entity audit
stream. Xallet-managed same-host volumes are declared at application scope and
mounted by logical manifest ID; durable volume records use generated UUIDs.
Application DNS, cryptographic workload identity, cross-engine UDP, Apple
Container gateway access, and synchronized cross-node storage remain future
slices.

## Summary

Managed OCI Applications let one Xallet application place OCI workloads across
Docker, Podman, and Apple Container while retaining one lifecycle, service
catalog, dependency graph, and connectivity model.

`xalletd` is the cluster controller. User-facing clients submit specifications
and desired state, then observe status. They do not invoke Docker, Podman, or
Apple Container directly and are not responsible for keeping workloads alive.

OCI makes an image portable. It does not make an engine's networks, volumes,
secrets, lifecycle, or service discovery portable. A Docker bridge, Podman
network, and Apple Container network are separate infrastructure even when
they have the same name. The first implementation must therefore avoid
presenting them as one shared network.

Xallet should instead:

1. parse one application specification;
2. select an eligible engine for each service;
3. ask engine adapters to create and supervise containers;
4. publish declared service endpoints through a host-side gateway;
5. give workloads stable, Xallet-owned names for reaching one another; and
6. record placement, health, connections, and lifecycle changes in the Xallet
   control plane.

This fits Xallet's existing model: engines are runtime capabilities of a host
node, workloads declare requirements, and placement resolves requirements to
available capabilities.

## Product Shape

The operator experience should look like:

```text
xallet workload plan ./xallet-application.yaml
xallet workload up ./xallet-application.yaml
xallet workload ps
xallet workload logs api
xallet workload down ./xallet-application.yaml
```

The desktop application should expose the same operations as a visual plan:

```text
SERVICE    ENGINE           ENDPOINT                     STATUS
api        docker           http://api.myapp.xt:8080     healthy
worker     podman           -                            running
database   apple-container  tcp://database.myapp.xt:5432 healthy
```

Before applying a plan, Xallet should explain:

- which engine will run each service;
- why that engine was selected;
- which host ports, routes, volumes, and secrets will be created;
- which requested features are unsupported; and
- which traffic crosses an engine boundary.

## Terminology

- **Application:** a group of services managed as one desired state.
- **Service:** a scalable workload definition backed by an OCI image.
- **Instance:** one running container for a service.
- **Engine:** Docker, Podman, Apple Container, or a future OCI-capable backend.
- **Engine adapter:** the Xallet implementation that translates lifecycle
  operations into one engine's API or CLI.
- **Placement:** the selected node and engine for a service instance.
- **Endpoint:** a named TCP, HTTP, WebSocket, or UDP interface exposed by a
  service.
- **Gateway:** the Xallet-owned host process that connects endpoints across
  otherwise isolated engine networks.
- **Application domain:** a stable `.xt` DNS suffix assigned to an application,
  such as `dev.myapp.xt`.

Use `engine` for Docker/Podman/Apple selection. Xallet's application format is
owned by Xallet and is not delegated to another orchestration parser.

## Goals

- Run services from one application on Docker, Podman, and Apple Container.
- Keep portable image, command, environment, endpoint, dependency, and volume
  concepts explicit.
- Support explicit placement and capability-based automatic placement.
- Give services stable endpoint names independent of their selected engine.
- Provide deterministic `plan`, `up`, `down`, `ps`, `logs`, and health
  behavior.
- Keep engine-specific operations behind replaceable adapters.
- Make cross-engine access visible in policy and audit.
- Leave a path from same-device execution to multiple Xallet host nodes.

## Non-goals for the MVP

- A shared cross-engine layer-2 network.
- Compatibility with every third-party orchestration property.
- Cross-engine Unix sockets, shared PID/IPC namespaces, or `network_mode:
  service:...`.
- Live migration of a running container between engines.
- Implicitly shared writable engine-native volumes.
- Kubernetes compatibility or a general cluster scheduler.
- Hiding material behavioral differences between engines.

Unsupported features should fail during planning in strict mode. They should
never be silently approximated when that changes isolation or security.

## Proposed Application Specification

Xallet consumes its own strict application document. The `x-xallet` namespace
holds Xallet-specific placement, endpoint, and policy extensions.

```yaml
name: mixed-runtime-demo

x-xallet:
  mode: strict
  domain: dev.mixed-runtime-demo.xt
  placement:
    strategy: prefer-local

volumes:
  data:
    driver: engine-local
    scope: engine
    access: single-writer
    lifecycle: retain

services:
  api:
    image: ghcr.io/example/api:1.4.0
    x-xallet:
      engine:
        prefer: [docker, podman]
        require:
          - platform.linux
          - network.tcp
      endpoints:
        http:
          target: 8080
          protocol: http
          visibility: application
    environment:
      DATABASE_URL: tcp://database.dev.mixed-runtime-demo.xt:5432
    depends_on:
      database:
        condition: service_healthy

  worker:
    image: ghcr.io/example/worker:1.4.0
    x-xallet:
      engine:
        require: [platform.linux]
        avoid: [docker]
    environment:
      API_URL: http://api.dev.mixed-runtime-demo.xt:8080

  database:
    image: postgres:18
    x-xallet:
      engine:
        pin: apple-container
      endpoints:
        postgres:
          target: 5432
          protocol: tcp
          visibility: application
    mounts:
      - volume: data
        target: /var/lib/postgresql/data
    healthcheck:
      test: [CMD-SHELL, pg_isready -U postgres]
      interval: 5s
      timeout: 3s
      retries: 20
    secrets:
      - postgres_password

secrets:
  postgres_password:
    x-xallet:
      source: local-secret-store

```

The MVP extension surface should remain small:

```yaml
x-xallet:
  engine:
    pin: docker                    # exactly one engine
    prefer: [apple-container]      # ordered soft preference
    avoid: [podman]                # soft negative preference
    require: [network.tcp]         # hard capabilities
  endpoints:
    http:
      target: 8080
      protocol: http
      visibility: application     # private, application, host, or entity
```

`pin` and `prefer` are mutually exclusive. A pinned engine that is unavailable
or incompatible makes the plan invalid.

## Relationship to Service Registry Manifests

The application specification and current
`infra/registry/services/*.xallet.yaml` files serve different purposes:

- a registry manifest describes a reusable workload and its eligible runners;
- an application specification composes workload instances and their
  dependencies;
- a resolved plan binds every instance to one node, engine adapter, endpoint,
  secret source, and volume source.

Existing registry services can opt into federated execution by adding engine
requirements to a local runner:

```json
{
  "runners": {
    "local": {
      "driver": "oci",
      "image": "example/service:1.0.0",
      "engine": {
        "prefer": ["docker", "podman", "apple-container"],
        "require": ["network.tcp"]
      }
    }
  }
}
```

There is no legacy Docker-specific orchestration driver. Registry container
targets use `driver: "oci"` and are always owned by `xalletd`.

## Architecture

```text
Application document
        |
        v
 Parser and normalizer
        |
        v
 Capability inventory ---- Docker adapter
        |                  Podman adapter
        |                  Apple adapter
        v
 Placement planner
        |
        v
 Resolved application plan
        |
        +----> Secret and volume preparation
        +----> Endpoint allocations
        +----> Engine create/start operations
        +----> Health and dependency controller
        +----> Gateway routes and application DNS
        |
        v
 Desired/observed state + audit
```

### Capability Inventory

At startup and on demand, `xalletd` probes available adapters and publishes an
inventory similar to:

```json
{
  "engineId": "apple-container",
  "nodeId": "node_local",
  "available": true,
  "version": "0.12.3",
  "capabilities": [
    "image.oci",
    "platform.linux.arm64",
    "network.tcp",
    "network.udp",
    "volume.bind",
    "volume.named",
    "secret.env",
    "health.exec"
  ],
  "limitations": [
    "host-access.requires-dns-domain",
    "platform.macos26",
    "hardware.apple-silicon"
  ]
}
```

Capability names are facts, not product promises. The planner decides whether
those facts satisfy a workload.

### Engine Adapter Contract

The internal Go interface can begin with:

```go
type ContainerEngine interface {
    ID() EngineID
    Probe(context.Context) (EngineInventory, error)
    Pull(context.Context, ImageRef, Platform) error
    Create(context.Context, InstanceSpec) (EngineInstance, error)
    Start(context.Context, EngineInstance) error
    Stop(context.Context, EngineInstance, time.Duration) error
    Remove(context.Context, EngineInstance) error
    Inspect(context.Context, EngineInstance) (ObservedInstance, error)
    Logs(context.Context, EngineInstance, LogOptions) (io.ReadCloser, error)
}
```

Network and volume methods may later become narrower optional interfaces:

```go
type NetworkManager interface {
    EnsureNetwork(context.Context, EngineNetworkSpec) (EngineNetwork, error)
}

type VolumeManager interface {
    EnsureVolume(context.Context, EngineVolumeSpec) (EngineVolume, error)
}
```

The planner must use declared capabilities rather than Go type assertions as
the user-visible compatibility contract.

### Adapter Implementations

#### Docker

Prefer the Docker Engine API through its local socket. A CLI implementation is
acceptable for the first spike if commands are structured arguments rather
than shell strings.

Expected baseline:

- OCI image pull;
- create/start/stop/remove;
- bind and named volumes;
- environment and secret-file mounts;
- published TCP/UDP ports;
- logs and inspect;
- Docker-local networks and DNS.

#### Podman

Prefer Podman's Docker-compatible API where behavior is compatible. Use native
Podman API operations for features that cannot be represented faithfully.
Rootless mode must be an inventory property because it changes port, mount,
and network behavior.

#### Apple Container

Start with the `container` CLI because the project is pre-1.0 and its APIs may
change between minor versions. Parse structured output where supported and
gate the adapter on:

- Apple silicon;
- supported macOS version;
- `container system status`;
- detected CLI version; and
- successful host-access configuration or an actionable setup requirement.

Each instance runs in a lightweight VM, so lifecycle latency and networking
must be measured rather than assumed equivalent to Docker.

## Cross-engine Networking

### MVP: Published Endpoints Through a Gateway

Every cross-engine connection goes through a Xallet gateway bound on the host:

```text
Docker service ----\
Podman service ------> Xallet endpoint gateway ----> Apple service
Apple service ------/             |
                                  +---- policy + audit
```

For an endpoint, Xallet allocates a host listener and asks the selected engine
to publish the container's target port to that listener. The gateway maintains:

```text
application + service + endpoint
    -> protocol
    -> host listener
    -> engine-published address
    -> health
    -> visibility and grant policy
```

The implemented gateway supports:

- transparent TCP stream forwarding, including HTTP and WebSocket traffic;
- automatic listener and per-replica backend-port allocation;
- round-robin replica selection with failed-dial fallback; and
- connection and failed-upstream counters exposed by the application routes
  API.

HTTP-aware policy, request audit, and UDP remain deferred until their dedicated
transport and security test matrices are implemented.

### Stable Service Discovery

Containers receive an engine-specific route to the host gateway:

- Docker: `host.docker.internal` where available, with explicit host-gateway
  setup where required;
- Podman: detected host gateway/DNS behavior for the active rootless or
  rootful configuration;
- Apple Container: an application-managed host domain configured through the
  Apple Container DNS facility.

Xallet should expose stable logical names such as:

```text
api.dev.mixed-runtime-demo.xt
database.dev.mixed-runtime-demo.xt
```

The exact first implementation can use either:

1. injected `/etc/hosts` entries that point all application names at the
   reachable host gateway; or
2. an application DNS listener plus per-engine DNS configuration.

Injected hosts entries are the smaller MVP. Application DNS is the desired
steady state because instances and aliases can change without recreation.

Port preservation is important. If `database.myapp.xt:5432` is promised, the
gateway should listen on the advertised logical port from the container's
perspective. When multiple applications reuse the same ports, give each
application a distinct gateway IP where the host supports it; otherwise inject
explicit endpoint URLs with allocated ports. Xallet must never rely on one
global host port namespace while pretending collisions cannot happen.

### Visibility

Endpoint visibility is explicit:

- `private`: only other instances on the same engine-local network;
- `application`: reachable from services in the same Xallet application;
- `host`: also reachable from the local host;
- `entity`: routable through authorized Xallet nodes.

`entity` is not part of the MVP data plane. It connects this proposal to the
existing node graph and route/grant model for a later multi-node phase.

### Why Not an Overlay First?

A WireGuard or userspace overlay could eventually give every instance a stable
address across engines and nodes. It also introduces per-container agents,
packet routing, DNS, MTU, privileges, key distribution, and platform-specific
failure modes before basic lifecycle is proven.

The gateway approach supports the most useful application protocols and makes
cross-boundary access governable. An overlay should be added only for workloads
that require direct addressability or protocols the gateway cannot carry.

## Volumes and Data

The implemented application storage model has two explicit drivers:

- `engine-local` with `scope: engine` creates an engine-native named volume;
- `xallet-local` with `scope: host` creates a UUID-backed Xallet host directory
  that compatible engines on that host can bind mount.

The YAML volume key is a stable manifest ID. It is never the runtime volume
identity. Xallet generates a UUID when the application is first saved and uses
`/api/volumes/{uuid}` for canonical storage lookup.

Access is explicit: `single-writer`, `shared`, or `read-only-many`. Planning
rejects an engine-local volume used across engines, multiple writable instances
for single-writer storage, and writable mounts for read-only-many storage.
Runtime records track ownership, resolved location, instance attachments,
status, lifecycle, and host-directory byte usage. `retain` survives application
shutdown; `application` is deleted during shutdown or failed-start rollback.
Stopped, unattached retained storage can be explicitly deleted through its
UUID path before removing the logical volume from the application definition.

This is a same-host bridge. Snapshot/export/import, quotas, encryption,
cross-node replication, and stateful migration remain later storage slices.

## Secrets

Application documents contain secret references, never values. During apply:

1. Xallet resolves the reference through the node's local secret store.
2. The adapter selects a supported delivery mechanism.
3. Prefer a read-only file mount.
4. Allow environment delivery only when the manifest explicitly permits it.
5. Record that delivery occurred without recording the value.

Remote nodes receive only the secrets required by their placed workloads and
only after the relevant grant/approval policy is satisfied.

## Planning and Placement

Placement is deterministic:

1. Expand the application document and registry references.
2. Validate syntax and reject unsupported cross-service features.
3. Probe nodes and engine adapters.
4. Filter candidates by hard requirements.
5. Apply `pin`, `prefer`, `avoid`, data locality, architecture, and node
   placement.
6. Produce a resolved plan with reasons.
7. Require approval when the plan creates external listeners, moves data, or
   sends secrets to a remote node.

An example plan fragment:

```json
{
  "serviceId": "database",
  "instanceId": "mixed-runtime-demo.database.1",
  "nodeId": "node_local",
  "engineId": "apple-container",
  "reason": "engine pinned by application",
  "image": {
    "reference": "postgres:18",
    "platform": "linux/arm64",
    "digest": "sha256:..."
  },
  "endpoints": [
    {
      "name": "postgres",
      "targetPort": 5432,
      "visibility": "application"
    }
  ]
}
```

Resolve mutable image tags to digests during planning and retain both the
source reference and selected digest.

## Desired and Observed State

The application controller stores:

- application specification and revision;
- resolved plan;
- instances and engine-native IDs;
- desired and observed lifecycle state;
- endpoint allocations and gateway routes;
- volume bindings;
- health observations;
- dependency conditions; and
- last error and retry state.

Suggested lifecycle:

```text
pending -> preparing -> created -> starting -> running -> healthy
                         |           |          |
                         +---------> failed <---+

running -> stopping -> stopped -> removed
```

Lifecycle actions should be idempotent. Re-running `up` reconciles actual state
with the saved plan rather than blindly creating duplicate containers.

## Failure Behavior

- Engine unavailable before apply: do not start any service in atomic mode.
- Engine fails during apply: stop newly started dependents and preserve enough
  state for retry or cleanup.
- Gateway unavailable: mark application-visible endpoints unhealthy even when
  containers remain running.
- Dependency unhealthy: do not start dependents whose declared condition is
  unsatisfied.
- Engine disappears after startup: mark instances unknown/unreachable, retain
  desired state, and retry inspection with backoff.
- Partial `down`: retain engine-native IDs and surface cleanup actions.

The MVP should default to atomic application startup. A later `best-effort`
mode can be explicit.

## Security Model

- Treat each engine socket/API as privileged host authority.
- Do not mount Docker or Podman sockets into application containers.
- Keep adapter operations in `xalletd`.
- Bind application gateway listeners to the narrowest reachable host address.
- Enforce endpoint visibility before creating a listener.
- Apply Xallet grants to future `entity` endpoints.
- Audit placement, secret delivery, listener creation, connection metadata,
  image digest changes, and privileged capability requests.
- Reject privileged containers, host networking, devices, and arbitrary socket
  mounts by default; require an explicit workload declaration and approval.

## API Sketch

```text
GET    /api/engines
POST   /api/engines/probe

POST   /api/applications/plan
POST   /api/applications
GET    /api/applications
GET    /api/applications/{id}
PUT    /api/applications/{id}
DELETE /api/applications/{id}

POST   /api/applications/{id}/up
POST   /api/applications/{id}/down
GET    /api/applications/{id}/instances
GET    /api/applications/{id}/events
GET    /api/instances/{id}/logs
```

Mutating operations should accept an idempotency key. `plan` is read-only and
returns warnings, required approvals, and a plan fingerprint.

## Repository Mapping

The proposal maps to this repository without introducing a parallel backend:

```text
backend/internal/runtime/
  engine.go                 adapter contracts and inventory
  engine_docker.go          Docker implementation
  engine_podman.go          Podman implementation
  engine_apple.go           Apple Container implementation
  application_types.go      spec, plan, desired and observed state
  application_planner.go    validation and placement
  application_controller.go reconciliation
  endpoint_gateway.go       listeners and forwarding
  application_api.go        HTTP handlers

registry/schemas/
  xallet-application.schema.json

frontend/libs/runtime-core/
  shared application, engine, plan, and state types
```

Keep `backend/internal/runtime` as the active control-plane core. Do not create
a separate orchestration service.

## Delivery Slices

### Slice 0: Compatibility Probe

- Define `EngineInventory`.
- Detect Docker, Podman, and Apple Container.
- Report versions, availability, architecture, rootless state, and baseline
  capabilities through `GET /api/engines`.
- Add table-driven probe parsing tests with recorded command outputs.

This slice makes no container changes.

### Slice 1: One OCI Service, Explicit Engine

- Define the minimal application schema.
- Implement `plan`, `up`, `ps`, `logs`, and `down` for one service.
- Require `engine.pin`.
- Support image, command, environment, bind mounts, published TCP ports, and
  basic health inspection.
- Persist resolved engine-native IDs.

No cross-engine networking is required yet.

### Slice 2: Multi-service Lifecycle

- Add dependency ordering and health conditions.
- Add deterministic naming and labels.
- Make reconciliation idempotent.
- Add atomic rollback for a failed startup.

### Slice 3: Cross-engine TCP/HTTP

- Implement endpoint declarations.
- Allocate host listeners.
- Add gateway TCP and HTTP/WebSocket forwarding.
- Inject stable endpoint URLs and service aliases.
- Test Docker-to-Podman, Podman-to-Apple, and Apple-to-Docker paths.

### Slice 4: Registry Integration

- Add the `oci` registry runner.
- Allow registry services to declare engine requirements.
- Migrate local container workloads to direct managed OCI lifecycle.
- Show plan reasons and engine health in the desktop console.

### Slice 5: Policy and Multiple Nodes

- Add `entity` endpoint visibility.
- Feed placement from entity node capabilities.
- Route cross-node endpoints through authenticated tunnels.
- Connect secret delivery and external listeners to approvals and grants.

## Test Matrix

The acceptance matrix should distinguish same-engine from cross-engine paths:

| Source | Target | TCP | HTTP/WS | DNS | Restart |
| --- | --- | --- | --- | --- | --- |
| Docker | Podman | required | required | required | required |
| Podman | Docker | required | required | required | required |
| Docker | Apple | required | required | required | required |
| Apple | Docker | required | required | required | required |
| Podman | Apple | required | required | required | required |
| Apple | Podman | required | required | required | required |

Also test:

- missing engine and incompatible architecture;
- rootless Podman;
- conflicting endpoint ports;
- mutable tag resolving to a new digest;
- engine restart and stale native IDs;
- unhealthy dependencies;
- gateway restart;
- secret redaction in logs and state;
- cleanup after partial apply; and
- Apple Container host-domain setup absent or lost after restart.

Integration tests must skip with an explicit reason when an engine is not
available. Unit tests use fake adapters and must cover planning and rollback
without requiring installed engines.

## MVP Success Criteria

The first credible demonstration is:

1. run an HTTP API with Docker;
2. run a worker with rootless Podman;
3. run PostgreSQL with Apple Container;
4. start all three from one application document;
5. let the API reach PostgreSQL and the worker reach the API by stable Xallet
   endpoint names;
6. show placement, logs, health, and cross-engine routes in one `xalletd`
   state view; and
7. stop and clean up all three idempotently.

The demo is successful because the services communicate through an explicit
Xallet data plane, not because unrelated engine networks have been made to
look identical.

## Decisions to Validate During the Spike

- Whether all three engines can reliably reach one host gateway address on the
  supported macOS configuration.
- Whether per-application loopback aliases are practical for preserving
  logical ports without collisions.
- Whether Docker and Podman APIs provide enough common behavior to share an
  adapter core without masking important differences.
- Which Apple Container structured outputs are stable enough to parse.
- Whether endpoint URL injection is sufficient for the first release or
  application DNS is required immediately.
- Whether the initial gateway belongs inside `xalletd` or in a supervised
  helper process with reduced privileges.
