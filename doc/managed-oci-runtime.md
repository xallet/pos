# Managed OCI Runtime

Xallet treats Docker, Podman, and Apple Container as host adapters beneath
`xalletd`. Clients submit desired state; they do not own container CLI
lifecycle.

## Registry workloads

Service manifests are YAML files under `infra/registry/services/*.xallet.yaml`.
An OCI runner can pull an image or build it from a `Containerfile`:

```yaml
id: example-api
name: Example API
version: 0.1.0
summary: Example managed OCI workload
category: example
capabilities: [oci-container, network-listener]
runners:
  local:
    driver: oci
    image: example/api:local
    engine:
      pin: docker
      require: [image.oci, network.tcp]
    build:
      context: infra/workloads/example-api
      file: Containerfile
    replicas: 1
    secrets:
      API_TOKEN:
        environment: EXAMPLE_API_TOKEN
        required: true
    resources:
      cpus: "1.0"
      memory: 512m
      pidsLimit: 256
    endpoints:
      http:
        capability: example.request
        target: 8080
        published: 18080
        protocol: http
        visibility: host
    volumes:
      - source: example-data
        target: /var/lib/example
        type: named
        lifecycle: retain
```

An HTTP endpoint is published into the trusted node capability graph only when
it explicitly declares `capability`. Starting the workload enables the node
endpoint; stopping it disables the endpoint. `entity` visibility additionally
requires a non-loopback `XALLET_ADVERTISE_HOST`. Ports without a capability
remain ordinary container ports and are never assumed to accept Xallet
delivery envelopes.

Secret references persist only the environment-variable name or file path.
The resolved value is read immediately before container creation and is not
written into Xallet application state.

Every registry OCI runner must explicitly declare `engine.pin`. Built-in values
are `docker`, `podman`, and `apple-container`. Engine IDs are intentionally
open-ended: another OCI adapter can use its own stable ID after that adapter is
registered with the host runtime. Xallet never silently changes a pinned
workload from one engine implementation to another.

Source-built workloads must explicitly provide both `build.context` and
`build.file`. Image-only workloads provide `image` and do not need a
`Containerfile`.

### Service definitions and workload identity

The YAML file declares a portable service definition. Its `id` is stable and
human-readable, but it is not a workload identifier and the file must not
declare a workload UUID.

When `xalletd` first registers the definition, it generates a UUID and persists
the association:

```json
{
  "workloadId": "550e8400-e29b-41d4-a716-446655440000",
  "id": "example-api"
}
```

Canonical workload operations use that UUID:

- `GET /api/workloads/{workloadId}`
- `PUT /api/workloads/{workloadId}/desired`
- `POST /api/workloads/{workloadId}/start`
- `POST /api/workloads/{workloadId}/stop`
- `GET /api/workloads/{workloadId}/logs`

Clients can discover workload IDs through `GET /api/workloads` or resolve one
service definition with `GET /api/workloads/by-service-id/{id}`. The resolver
returns `Content-Location: /api/workloads/{workloadId}`. A service-definition
ID is rejected when used in the canonical UUID path.

For distributed planning, `PUT /api/inventories/local` publishes the
current host's OCI engine observations into the signed entity replication
stream. `PUT /api/workloads/{workloadId}/placement` then records a compatible
trusted host and engine. Placement is currently planning state; remote
lifecycle commands can be signed and dispatched with
`POST /api/workloads/{workloadId}/placement/dispatch`. A validated target
registers that workload UUID, records desired state, and lets its normal
reconciler perform the OCI lifecycle.

Off-device actions require a workload grant. Grants declare the service ID,
optional target host, allowed `start`, `stop`, `logs`, and `exec` actions, and
either `automatic` or `every-time` approval. Every-time grants return a pending
approval from the first dispatch attempt; after approval, retrying with its
`approvalId` performs the signed operation.

`POST /api/workloads/{workloadId}/replicas` creates cross-host members with
separate workload UUIDs. The returned members can be dispatched independently
through their canonical UUID paths.
`GET /api/workloads/{workloadId}/observations` exposes replicated health and
observed state.

## Control-plane model

Xallet combines the useful operational model of Docker Compose and Kubernetes:

- Like Compose, one definition groups services, images/builds, commands,
  networks, volumes, dependencies, and published endpoints.
- Like Kubernetes, clients submit desired state and a controller continuously
  reconciles persisted intent against observed instances.
- Engine placement is explicit per service, similar to selecting a runtime
  class, while required capabilities prevent incompatible placement.
- Replicas, health-gated dependencies, revisioned rolling replacement, resource
  constraints, and durable observed state belong to `xalletd`, not to a shell
  script wrapping an OCI CLI.

Each controller remains host-scoped, while the entity control plane can now
select a trusted host and dispatch signed desired state to it. Entity ingress,
fresh health observations, and explicit cross-Computer routes are coordinated
through the control plane; the OCI engine itself remains private to the
selected Computer. Distributed Pocket replicas, stateful migration, and
automatic recovery remain separately constrained by their XNI/XSI contracts.

The next internal scheduling unit is a **Pocket**. Each service replica compiles
to a Pocket with a generated UUID, selected host and runtime, container
observations, and network/volume attachments. The proposed XRI, XNI, and XSI
boundaries adapt the working engine, gateway, and volume systems without
claiming Kubernetes CRI/CNI/CSI protocol compatibility. See
[Pockets and Runtime Interfaces](pockets-runtime-interfaces.md).

## Pockets

Pocket creation accepts two representations of the same desired state:

- a versioned YAML Pocket resource (`apiVersion`, `kind`, `metadata`, `spec`)
  with `Content-Type: application/yaml`, intended for portable authoring; and
- the established flat JSON API representation with
  `Content-Type: application/json`, intended for the desktop client and other
  programmatic callers.

YAML does not need a `$schema` field inside the authored resource. The optional
schema for editor and CI validation is
`infra/registry/schemas/xallet-pocket.schema.json`. See
[Pockets and Runtime Interfaces](pockets-runtime-interfaces.md#pocket-yaml-resource)
for the resource shape and examples.

- `POST /api/pockets` creates a Pocket, its Manager setup, and its scheduled Items from either representation.
- `PUT /api/pockets/{pocketId}` updates a Pocket from either representation.
- `GET /api/pockets` lists Pockets and their live Loads.
- `GET /api/pockets/{pocketId}` returns one Pocket.
- `GET /api/pockets/{pocketId}/items` returns Item health aggregated from Loads.
- `GET /api/pockets/{pocketId}/loads` returns the Pocket's live Loads.
- `GET /api/loads/{loadId}` and its subroutes expose individual Load state and
  operations.

The former `/api/applications` composition endpoint has been removed. Planning,
placement, and reconciliation are now internal Pocket controller operations.

Applications can declare:

- multiple services and dependency ordering;
- `service_started` and engine-backed `service_healthy` dependencies;
- replicas, with stable replica identities;
- engine pin/prefer/avoid and capability requirements;
- named application networks and service DNS aliases;
- UUID-backed Xallet volumes and engine-local named volumes;
- `single-writer`, `shared`, and `read-only-many` access policy;
- retained or application-lifecycle storage;
- CPU, memory, PID, GPU, and host-device constraints;
- environment and file-backed secret references;
- container commands, users, working directories, read-only root filesystems,
  ports, bind mounts, and OCI platforms.

### Storage across container engines

OCI portability covers images and Xallet's workload intent; it does not make
engine-native storage portable. A Docker named volume and a Podman named
volume with the same name are separate objects, especially on macOS where the
engines can run in separate Linux VMs. Xallet therefore rejects an application
that tries to attach one named-volume source to services placed on different
engines.

For services on different engines on the same Xallet host, prefer a top-level
Xallet-managed volume. The YAML map key is its stable manifest ID; it is not
the runtime storage ID. When the application is first saved, `xalletd`
generates and persists a separate volume UUID and provisions the host directory
at `.xallet/storage/volumes/<volume-uuid>`:

```yaml
volumes:
  shared-data:
    driver: xallet-local
    scope: host
    access: shared
    lifecycle: retain

services:
  producer:
    image: example/producer:1
    mounts:
      - volume: shared-data
        target: /shared
    x-xallet:
      engine:
        pin: docker
  consumer:
    image: example/consumer:1
    mounts:
      - volume: shared-data
        target: /shared
    x-xallet:
      engine:
        pin: podman
```

`driver: engine-local` creates an engine-native named volume and requires
`scope: engine`; planning rejects mounts that span engines. `driver:
xallet-local` requires `scope: host` and can bridge Docker and Podman when both
engines can bind the Xallet host path. This is still same-host storage, not
automatic cross-node replication.

Access policy is enforced during planning. `single-writer` permits one writable
service instance, `read-only-many` requires every mount to set `readOnly: true`,
and `shared` permits concurrent writers. Workloads remain responsible for using
a data format that is safe under the selected policy.

The volume record tracks its UUID, manifest ID, driver, ownership, status,
resolved host or engine location, instance attachments, and byte usage.
`lifecycle: application` storage is deleted on application shutdown;
`lifecycle: retain` storage survives and becomes ready for the next start.

Storage inventory uses UUID paths:

- `GET /api/volumes`
- `GET /api/volumes/{volumeUuid}`
- `DELETE /api/volumes/{volumeUuid}` after its application is stopped
- `GET /api/volumes?applicationId={pocketId}`

Raw `bind` mounts and the older per-service `type: xallet` form remain accepted
for compatibility, but they do not provide the full logical-volume inventory.

### Networking across engines

Native Docker and Podman networks remain engine-local. Xallet rejects a named
application network when its members are placed on different engines unless
the network explicitly declares `scope: xallet`:

```yaml
networks:
  services:
    scope: xallet

services:
  api:
    image: example/api:1
    networks: [services]
    x-xallet:
      engine:
        pin: docker
      endpoints:
        http:
          target: 8080
          protocol: http
          visibility: application

  worker:
    image: example/worker:1
    networks: [services]
    x-xallet:
      engine:
        pin: podman
```

At application start, Xallet allocates a gateway listener plus one loopback
backend port per producer replica. The plan is updated with those runtime
allocations and the worker receives a URL such as
`XALLET_SERVICE_API_HTTP_URL=http://api.<application>.xt:49152`. The OCI engine
publishes `container:8080` only to its assigned loopback backend port; consumers
connect to the Xallet listener instead of directly to Docker or Podman.

`published` is now optional for cross-engine Pocket Item endpoints. When set,
it requests a stable Xallet gateway port; when omitted, Xallet chooses one.
The gateway provides transparent HTTP, WebSocket, and TCP forwarding,
round-robin selection across replicas, and connection-level failover when an
upstream cannot be reached. Pocket route observations report the
resolved URLs, gateway/backend ports, connection count, and failed upstream
dials. Application-visible listeners reject source addresses that are neither
loopback nor private; broader `host` and `entity` visibility remains explicit.
Accepted, forwarded, rejected, and unavailable-upstream events are written to
Xallet's durable entity audit stream and are visible through `GET /api/audit`.
Those records identify only the declared route and transition; connection
source addresses and private upstream targets stay inside the gateway Package.

Cross-engine UDP, `internal` Xallet networks, Apple Container gateway access,
application DNS, cryptographic workload identity at the listener, and
cross-node overlay networking remain pending. Requested gateway-port
collisions fail when the application starts.

A fixed published host port cannot be attached to multiple replicas. Such a
service must use a `scope: xallet` application network so the gateway can
allocate separate replica backends.

## Engine operations

- `POST /api/engines/{engine}/login` authenticates using password stdin. Xallet
  does not persist the submitted password.
- `GET /api/engines/{engine}/events?since=...&until=...` returns managed
  container events for a bounded interval.
- `POST /api/engines/{engine}/prune-images` and `prune-volumes` require
  `{"confirm":true}` and filter for Xallet-managed resources.

Advanced features are capability-gated. Docker and Podman currently expose
managed networks, exec, metrics, events, resource limits, device mounts, and
volume lifecycle. Docker additionally advertises GPU assignment. Apple
Container remains available for the common pull/build/create/start/inspect/log/
stop/remove path.

## Real-engine acceptance checks

`TestDockerManagedOCILoadAcceptance` is an opt-in Docker smoke test for the
full local operator path: Computer inventory, OCI foundation resolution,
Supervisor-to-Pocket materialization, XRI container lifecycle, managed
container observation, and teardown. It creates one uniquely named,
Xallet-labelled container and removes it before returning:

```sh
cd pkg/backend
XALLET_DOCKER_ACCEPTANCE=1 go test ./internal/runtime -run '^TestDockerManagedOCILoadAcceptance$' -count=1 -v
```

It uses `redis:7-alpine` by default with pull policy `never`, so the image must
already be local. Set `XALLET_DOCKER_ACCEPTANCE_IMAGE` to use another local
long-running image. The existing Docker/Podman interoperability smoke remains
available when both daemons are running.

## Current boundary

Continuous desired-state convergence now applies to registry workloads and
standalone multi-service applications on one Xallet host. The distributed
control plane now publishes runtime inventory, selects a trusted compatible
host, and dispatches signed start/stop intent for a UUID-addressed workload.
Networked services can roll to a new revision before the previous instances
are removed. Health-aware entity ingress and explicit per-Load cross-Computer
placement are implemented. Distributed Pocket replicas, automatic scale-down,
and explicit stateful snapshot handoff are implemented. Automatic live-volume
migration, ACME certificate provisioning, and rolling replacement of
fixed-host-port services remain future work. ACME and public DNS belong in
separately installed Organizer Packages; see
`doc/ingress-provider-boundary.md`.
