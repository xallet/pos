# Xallet Pockets and Runtime Interfaces

Status: active runtime contract

## Purpose

Xallet needs a stable unit for the user's complete execution intent. That unit
is a **Pocket**. A Pocket contains one or more declared **Items**. Items
declare executable work, Computer foundations, or Organizer-driven desired
state. Provisioning belongs to an Organizer Item, either registry-backed or
through explicit approved Pocket commands; `spec.setup` does not exist.

[Pocket Definition Interoperability](plans/definition-interoperability.md)
defines the direction for independently distributed extensions that turn
Compose, Dev Container, GitHub Actions, Servflow and other definitions into
default Pocket plans. Format support is not bundled into Xallet core. Pocket
creation and startup still use generic validation and admission. Contribution
contracts and individual integrations remain proposed, not compatibility
claims of the active runtime contract.

When an Item is materialized on a node, Xallet creates a live **Load**. A Load
is the observed runtime realization of an Item: an active execution package, a
live container, or a running virtualizer.

A Pocket is Xallet's user-defined placement, identity, lifecycle, networking,
storage, and policy unit. It is similar to a pod or application group, but it
is defined from the entity's intent and may contain heterogeneous Items. The
design takes the useful separation behind Kubernetes CRI,
CNI, and CSI, but it does not make Xallet a Kubernetes implementation and does
not claim compatibility with those protocols.

The Xallet-native interfaces are provisionally named:

- **XRI — Xallet Runtime Interface:** prepares and supervises a Pocket on a
  runtime adapter.
- **XNI — Xallet Network Interface:** gives a Pocket network attachments,
  service identity, routes, and policy.
- **XSI — Xallet Storage Interface:** provisions logical volumes and manages
  Pocket mount lifecycle.

The names describe control-plane boundaries. Their native implementations can
remain internal Go interfaces, while separately installed providers use the
versioned `xallet.plugin.v1` protocol. A plugin advertises its supported kinds
and capabilities before Xallet sends lifecycle operations.

## Pocket Model

A Pocket is the smallest user-defined execution intent Xallet schedules onto a
host. It has one generated UUID and contains one or more Items. Each Item may
produce one or more Loads.

The rules are:

1. A Pocket is placed on exactly one Xallet `host` node.
2. A Pocket selects exactly one runtime adapter for all of its containers when
   the Items are container-based; heterogeneous Items may use compatible
   adapters within the same Pocket.
3. A Pocket can contain heterogeneous Items, such as an organizer Item, a
   package Item, a container Item, and a virtualizer Item. Prerequisites are
   declared through an Organizer Item and verified against the Computer.
4. An Item replica normally compiles to one Load. Three replicas produce three
   Load UUIDs under the same Item and Pocket.
5. Init containers and sidecars can later share the Pocket's network and
   storage attachments when the selected runtime supports that behavior.
6. Services placed on different OCI engines are separate Pockets. XNI and XSI
   connect them through explicit Xallet-owned resources; Xallet must not
   pretend Docker and Podman share a native namespace.
7. A legacy application composition is represented as a PocketSpec with Items,
   networks, volumes, routes, and policies. The Pocket—not the legacy
   application wrapper—is the scheduling unit.

Registry and container compositions use the same model: each planned component
becomes a container Item in its Pocket, and each running replica becomes a
container Load linked through that Item. Registry definitions and direct Pocket
requests therefore share one runtime path.

### Pocket, Item, and Load

```text
Pocket = user-defined execution intent
  └── Item = organizer, foundation, package, container, or virtualizer
        └── Load = live runtime realization on a node
```

A Pocket with `spec.composition` is a multi-container Pocket. Its container
Items carry their image, environment, dependencies, engine placement, and
endpoints. The composition carries the shared domain, network, volume, and
placement topology. Xallet compiles that single Pocket to its OCI controller;
it does not expose a second Application or Compose resource. Each container
Item still materializes one or more Loads.

Examples:

```text
Pocket: customer-support
  Item: support-vm       kind=virtualizer
    Load: vz-instance-1  state=running
  Item: telegram-app     kind=container
    Load: container-1    state=running
  Item: prepare-node     kind=organizer
    State: ready
```

For provider-backed cloud targets, the Pocket carries organizer Items alongside
the workloads they control. A Cloudflare organizer Item can reconcile selected
Items, while a Terraform organizer Item can use Cloudflare, Vercel, and other
Terraform providers without Xallet implementing each provider API.

## Pocket YAML Resource

Pocket YAML is a versioned resource envelope, following the useful authoring
shape of Kubernetes resources. It deliberately does **not** require a
`$schema` field at the top of every file:

The same rule applies to authored registry service and plugin manifests:
schemas remain available for editor and CI validation, but are not embedded in
the resource documents themselves.

```yaml
apiVersion: xallet.io/v1alpha1
kind: Pocket
metadata:
  name: customer-support
spec:
  items:
    - id: prepare-node
      kind: organizer
      source: xallet.shell
      approval: required
      configuration:
        commands:
          - id: install-node
            run:
              darwin: { shell: zsh, script: brew install node }
              linux: { shell: bash, script: sudo apt-get install -y nodejs }
              windows: { shell: cmd, script: winget install OpenJS.NodeJS }
        verify:
          packages: [runtime.node]
    - id: terraform
      kind: organizer
      plugin:
        source: xallet.io/terraform
        version: ^0.1.0
      cwd: infra/customer-support
    - id: support-api
      kind: container
      source: support-api
      organizer: terraform
      desiredStatus: running
    - id: support-runtime
      kind: virtualizer
      runner: vz
      desiredStatus: running
```

Submit this document to `POST /api/pockets` with
`Content-Type: application/yaml`. `metadata.name` is the portable,
human-readable name. Omit `metadata.id` when creating a Pocket; Xallet
generates its UUID. To update an existing Pocket through
`PUT /api/pockets/{pocketId}`, the optional `metadata.id` must match the URL.

The same endpoints continue to accept the established JSON API representation
with `Content-Type: application/json`:

```json
{
  "name": "customer-support",
  "items": [
    { "id": "prepare-node", "kind": "organizer", "source": "xallet.shell", "approval": "required", "configuration": { "commands": [{ "id": "install-node", "run": { "darwin": { "shell": "zsh", "script": "brew install node" } } }], "verify": { "packages": ["runtime.node"] } } },
    { "id": "terraform", "kind": "organizer", "plugin": { "source": "xallet.io/terraform", "version": "^0.1.0" }, "cwd": "infra/customer-support" },
    { "id": "support-api", "kind": "container", "source": "support-api", "organizer": "terraform", "desiredStatus": "running" }
  ]
}
```

YAML is the portable, versioned authoring format. The flat JSON form remains
the compatibility and programmatic-client API; it is not a second Pocket
model. Both forms create the same persisted Pocket Items, Organizer State, and
live Loads.

### Core Items and Item uses

`spec.items` contains the named runtime foundations of a Pocket. Network,
storage, and display Items use `group: core` and produce State, not Loads. An
edge Item declares only the Core Item capabilities it consumes. This
keeps a browser, virtualizer, or other runtime separate from its private
network, persistent profile, and display surface.

Core locality is normalized into portable intent rather than being inferred by
each Computer: an omitted Network scope becomes `engine-local`; a
`local-durable` Storage Core becomes `driver: xallet-local`, `scope: host`, and
`access: single-writer`; `transferable-local` has the same local backing but
records its only permitted mobility operation as `transfer: snapshot` through
the explicit verified XSI handoff workflow;
an `engine-local` Storage Core becomes `driver: engine-local`, `scope: engine`,
and `access: single-writer`. An `external` Storage Core becomes
`driver: external`, `scope: provider`, and requires a provider ID plus an
opaque provider reference. The reference is an adapter input, never a path,
credential, signed URL, or exported provider data.
`xallet` network scope is explicit and still means the local Computer gateway,
not an entity-wide tunnel.

On reconciliation each Core Item publishes a privacy-safe State with its owning
Computer node ID, scope, and (for storage) XSI driver. It intentionally omits
host paths, native volume names, native network IDs, and engine socket details.
This gives an operator a usable answer to where a Pocket foundation is attached
without turning Computer inventory into a source of private machine data.

Display is also an observed Core rather than an unconditional declaration.
`host-native` requires an interactive native display, `host-x11` requires a
local X11 display, `oci-x11`/`oci-wayland` require a healthy OCI runtime, and
`virtualizer` requires an observed virtualizer Organizer. A blocked Display Core
blocks only the Items that declare `uses.display`; unrelated Items in the same
Pocket continue to reconcile.

The same state rule applies to native foundations: an `engine-local` XNI
Network Core and `engine-local` XSI Storage Core require a healthy observed OCI
runtime on a monitored Computer. They become `blocked` before an Item tries to
start; host-scoped XSI storage and the Xallet gateway scope remain available as
local control-plane foundations. An `external` XSI Core remains `blocked` until
the matching storage plugin reports the declared provider binding ready through
its typed, observe-only `storage` contract. Normal reconciliation never
creates, mounts, deletes, or exports provider storage; those remain explicit
provider workflows. Xallet never creates an empty local replacement.

```yaml
apiVersion: xallet.io/v1alpha1
kind: Pocket
metadata:
  name: jangolova-browser-workspace
spec:
  items:
    - id: private
      group: core
      kind: network
      mode: private
    - id: browser-profile
      group: core
      kind: storage
      class: local-durable
      lifecycle: retain
    - id: desktop
      group: core
      kind: display
      placement: oci-x11
      viewer: authenticated
    - id: browser
      kind: container
      source: xallet.chromium-target.oci
      desiredStatus: running
      uses:
        network: private
        storage:
          - ref: browser-profile
            mount: /data/browser-profile
        display: desktop
    - id: jangolova
      kind: container
      source: jangolova.engine-provider.oci
      desiredStatus: running
      uses:
        network: private
      connects:
        - item: browser
          endpoint: cdp
          engine:
            adapter: playwright
```

Jangolova is a container Item because its registered provider is an OCI Load.
It consumes the private network Core Item and connects to the Xallet-owned browser
endpoint; it does not own the browser, display, or storage. `uses.network` and
`uses.storage` lower to the existing OCI network and logical-volume planner
when `spec.composition` is selected. `uses.display` remains a typed display
attachment for the display runtime to resolve.

The document is strictly decoded: unsupported API versions, kinds, and unknown
fields are rejected. The JSON schema at
`infra/registry/schemas/xallet-pocket.schema.json` is available for editors
and CI validation, but it is not part of the authored resource.

## Container Composition Pocket

Use `spec.composition` when container Items must be planned together for
dependency ordering, shared networks or volumes, gateway routing, or placement
across Docker, Podman, and Apple Container. This is the Pocket form of a
Docker-Compose-like service graph:

```yaml
apiVersion: xallet.io/v1alpha1
kind: Pocket
metadata:
  name: support-stack
spec:
  composition:
    mode: strict
    domain: support-stack.xt
    rollout:
      strategy: rolling
      progressDeadlineSeconds: 300
      maxSurge: 1
      maxUnavailable: 0
  items:
    - id: api
      kind: container
      image: ghcr.io/example/api:1
      dependsOn:
        database:
          condition: service_healthy
      engine:
        prefer: [docker, podman]
      endpoints:
        http:
          target: 8080
          protocol: http
          visibility: application
    - id: database
      kind: container
      image: postgres:18
      engine:
        pin: apple-container
```

The full working example is
[`example/federated-compose.xallet.yaml`](../example/federated-compose.xallet.yaml).

The host resolves and installs that plugin from its configured registry
sources; it does not require users to provide an executable path.

Kubernetes uses the same organizer Item boundary. Its organizer Item `cwd` points to
a directory of Kubernetes manifests and `kubectl` receives the host's selected
cluster context through `KUBECONFIG` or the normal local kubeconfig:

```yaml
apiVersion: xallet.io/v1alpha1
kind: Pocket
metadata:
  name: customer-support-cluster
spec:
  items:
    - id: kubernetes
      kind: organizer
      plugin:
        source: xallet.io/kubernetes
        version: ^0.1.0
      cwd: infra/workloads/customer-support
```

Organizers default to `approval: required`. Validate and plan are safe
reconciliation steps; applying or removing remote resources pauses with an
organizer approval until the entity approves it:

```text
POST /api/pockets/{pocketId}/items/{organizerItemId}/organizer/approve
POST /api/pockets/{pocketId}/items/{organizerItemId}/organizer/reject
```

Set `approval: automatic` only for a deliberately trusted, unattended Pocket.

An Item is declarative and belongs to the Pocket definition. Its kind determines
what runtime record it materializes:

| Item kind | Materializes | Meaning |
| --- | --- | --- |
| `package`, `container`, `virtualizer` | `Load` | A schedulable live package, container, or virtualizer runtime. |
| `organizer` | `State` | A control-plane observation and approval state; it never becomes a Load. |

Organizer Items own provisioning state. A registry-backed organizer selects a
Computer Manager through its Service runner; `xallet.shell` executes an
explicit, approved Pocket command plan using a declared shell variant. Both
record the selected Computer, any explicitly selected Manager, approval,
audit, and verified Package observations in Organizer State.

A Load has its own identity, provider-native identity, placement, lifecycle,
health, and resource observations. An organizer State has plugin/provider
identity, approval, plan/apply status, native resource observations, and
endpoints. A Load can contain or expose child process observations when the
selected runtime supports them.

When an Item references an organizer, its Load is remote-owned. The organizer
plugin reports per-Item native IDs, endpoints, health, and status; xalletd
projects those observations onto the Load and does not start a local process,
container, or virtualizer for that Item.

Plugins are not a fifth live runtime kind. They are separately installed
provider components that implement operations for an organizer, manager,
package, virtualizer, container, network, or storage boundary. A Cloudflare or
Terraform plugin therefore implements Pocket control-plane intent; it does
not create a new `plugin` Load kind.

### Identity

Definition and item IDs remain human-readable YAML identifiers. Runtime
resources use generated UUIDs:

```text
service definition id     example-api             portable authoring identity
pocket id                 UUID                    user-defined execution intent
item id                   stable ID               declared Pocket component
load id                   UUID                    live runtime realization
container native id       engine-owned value      private adapter detail
volume id                 UUID                    durable storage identity
network attachment id     UUID                    runtime attachment identity
```

New definitions must not choose the Pocket UUID. Xallet generates it on
creation; it may be included only when updating that exact resource by its
canonical API URL. List and resolver APIs expose the relationship to the
definition, service, and replica.

### Pocket Record

A durable Pocket record should contain at least:

```yaml
pocketId: 018f4f85-7f55-7d8e-b6f4-1a3cd40d2b93
items:
  - id: api
    kind: container
    loadIds: [018f4f82-4018-7bc8-a062-07de8e33d932]
loads:
  - loadId: 018f4f82-4018-7bc8-a062-07de8e33d932
    serviceId: api
    desiredStatus: running
    status: running
createdAt: 2026-08-02T12:00:00Z
updatedAt: 2026-08-02T12:00:04Z
```

The record persists Xallet identity and observed state. Engine-native IDs are
stored only inside its container observations and never become public Pocket
identity.

### Lifecycle

The Pocket controller owns this state progression:

```text
planned -> scheduled -> preparing -> starting -> running
                                      |            |
                                      v            v
                                    failed <- stopping -> stopped
```

Preparation is ordered:

1. validate the grant, placement revision, runtime capabilities, and secrets;
2. prepare XSI volumes and reserve access modes;
3. prepare XNI networks, names, listeners, and policy;
4. ask XRI to create init and application containers;
5. start containers in declared order;
6. publish healthy endpoints and observed state.

Rollback runs in reverse order. Desired state is idempotent: retrying the same
revision must converge on the same Pocket rather than create another one.

### Rollout policy

A composed Pocket may declare `spec.composition.rollout`. The supported
strategy is `rolling`: Xallet starts replacement Loads, waits for each Item's
declared readiness condition, and only then retires the previous revision.
`progressDeadlineSeconds` bounds the complete replacement, including image
preparation and readiness checks. Omitting it uses a five-minute default; the
maximum is 24 hours. If the deadline expires or a replacement fails, Xallet
cleans up the replacement Loads and restores the previous healthy revision.
`maxSurge` and `maxUnavailable` are absolute Load counts. The controller runs
bounded replica batches, never creates more surge Loads than `maxSurge`, and
never stops more old Loads in a zero-surge batch than `maxUnavailable`. It
requires at least one of the two limits to be available when replacing an
existing replica. Zero or omitted `maxSurge` defaults to one; zero
`maxUnavailable` keeps the old Load running until its replacement batch is
ready. Durable network and volume attachment records are written after a
batch's provider work completes so concurrent provider calls cannot lose
state.

When an Item changes kind, source, runner, or configuration, Xallet retires its
old Loads by setting them to `stopped`, materializes replacement Loads, and
lets the reconciler perform provider cleanup. Removing an Item follows the same
stop-and-clean-up path while removing it from the user-facing Pocket view.

## XRI — Xallet Runtime Interface

XRI is conceptually related to Kubernetes CRI. It separates the Pocket
controller from a specific OCI engine.

An XRI runtime adapter is responsible for:

- probing availability, platform, version, and capabilities;
- pulling an OCI image or building it from the declared `Containerfile`;
- creating, starting, stopping, removing, and inspecting Pocket containers;
- applying command, environment, secrets, resources, devices, user, and
  filesystem settings;
- reporting container status, health, native IDs, exit information, and
  timestamps;
- providing logs, exec, metrics, and bounded event reads when supported; and
- implementing engine-local network and volume primitives requested by XNI or
  XSI.

The Pocket controller, not the adapter, owns UUIDs, desired state, retries,
placement, grants, audit, and cross-engine policy.

Runtime classes initially map to the existing adapters:

```text
docker            Docker XRI adapter
podman            Podman XRI adapter
apple-container   Apple Container XRI adapter
<future id>       another capability-advertising adapter
```

The Go runtime now exposes `XRI`, `XNI`, and `XSI` contracts. `ContainerEngine`
is retained as a compatibility name for an XRI provider, while optional engine
implementations satisfy XNI and XSI independently. The controller only asks an
adapter for the boundary it needs; clients never receive CLI behavior or
engine-native resource IDs.

## XNI — Xallet Network Interface

XNI is conceptually related to Kubernetes CNI, but it manages Xallet service
identity and governed routes in addition to native engine attachments.

XNI owns:

- logical network definitions and generated attachment UUIDs;
- attaching and detaching a Pocket from a network;
- Pocket-local aliases and stable `.xt` service names;
- endpoint publication, listener allocation, and backend registration;
- application, host, and entity visibility policy;
- health-aware HTTP, WebSocket, and TCP routing;
- source policy, grants, audit, and route observations; and
- future peer tunnels, entity DNS, UDP, and isolated network support.

XNI has two initial driver families:

- **engine-local:** ask the selected XRI adapter to create and attach a native
  Docker, Podman, or Apple Container network. It cannot span engines.
- **xallet:** attach the Pocket to the Xallet gateway and stable `.xt` naming
  package. This can connect separate Docker and Podman Pockets on one host
  without claiming they share a native bridge.

The network identity belongs to the Pocket. Individual containers receive the
attachment details required by their runtime, but consumers address the Pocket
through its declared service endpoints.

Pockets may communicate through explicitly bound, policy-controlled endpoints
without sharing a definition format, execution engine or lifecycle. Definition
extensions supply the format-specific mappings; XNI supplies the supported
connection boundary. See the proposed
[inter-Pocket composition model](plans/definition-interoperability.md#inter-pocket-composition).
This does not imply a generic inter-Pocket RPC or event bus is implemented.

The existing Pocket gateway, route environment injection, `.xt` host
mapping, network planning, visibility rules, and durable connection audit form
the first XNI implementation.

`prefer-local` remains the default composition strategy: it runs the Pocket's
container Items as one managed local OCI composition. A composition may now
declare `placement.strategy: distributed`. Its container Items materialize as
independent portable Loads, so each Item can receive an explicit local or
remote Computer placement through the existing signed placement command.
The portable YAML still does not name a Computer.

For a distributed Item connection, once both the consumer and provider have
placements and the provider reports a fresh ready observation for its exact
placement revision, the consumer Computer publishes and renews a route lease
with the provider's `.xt` hostname, target Computer, protocol, declared
published port, and expiry. A missing, stale, stopped, or unhealthy provider
releases that source lease; stopping the source consumer releases it as well,
even when its durable placement remains for a later restart. Cross-
Computer connections currently require an entity-visible published HTTP or WS
endpoint; replicas, portable build contexts, and cross-Computer `dependsOn`
remain deliberately blocked until their own XNI drivers can model those
semantics safely.

The signed peer gateway can carry those route-scoped HTTP requests today. The
source Computer realizes an active route as a credential-gated local proxy and
injects its `.xt` host mapping plus route URL into the consuming Container at
startup. The proxy strips that local credential and uses the signed peer
gateway; the credential and proxy port are runtime-only and never appear in
portable YAML or replication. A desired-running consumer remains `blocked`
until every declared distributed peer route is active. `engine-local`
networking remains anchored to its Computer and OCI runtime. Entity-wide DNS,
encrypted tunnels, UDP, and isolated peer networks are future explicit XNI
drivers. Docker and Podman are the currently verified consumer engines for
that host mapping; an Item selected for an unsupported engine, including the
current Apple Container adapter, blocks with an explicit XNI reason.

## XSI — Xallet Storage Interface

XSI is conceptually related to Kubernetes CSI. It separates logical storage
identity and policy from Docker or Podman volume commands.

XSI owns:

- logical volume definitions and generated volume UUIDs;
- provisioning, attachment, detachment, deletion, and usage observation;
- Pocket mount targets and read-only state;
- `single-writer`, `shared`, and `read-only-many` access arbitration;
- `retain` and `application` lifecycle policy;
- host and engine ownership records;
- preventing unsafe runtime movement without export/import; and
- snapshot, restore, and explicit verified snapshot import for
  `transferable-local` volumes; and
- future clone, quota, at-rest encryption, active replication, and live
  migration operations.

The initial drivers are:

- **xallet-local / host scope:** a UUID-backed Xallet directory that compatible
  engines on the same host can bind mount;
- **engine-local / engine scope:** a named volume owned by one runtime adapter.

Two storage contracts define the next portability boundary:

- **transferable-local:** still an `xallet-local` host directory, but eligible
  only for an explicit, stopped-source snapshot workflow. Xallet can create a
  gzip/tar snapshot artifact, record its size and SHA-256 digest, list its
  privacy-safe metadata, and restore it only to an empty stopped volume. A
  selected Nearby Link can transfer it by a signed handoff; the target imports
  and re-verifies the artifact before an explicit restore attestation. A
  resulting placement change remains separate. This is not live replication.
- **external / provider scope:** bytes remain owned by an external storage
  provider. A Pocket declares only `provider` and an opaque `reference`. An
  installed `storage` plugin may attest that this exact binding is available
  through a typed, observe-only request containing only Pocket ID, Item ID,
  provider, reference, access, and lifecycle. It returns readiness only; its
  native IDs, paths, credentials, and diagnostics are not persisted. Mount,
  creation, deletion, export, and replication remain explicit provider
  workflows. Xallet does not snapshot, delete, replicate, or infer provider
  credentials for this class.

The local snapshot API is intentionally narrow:

- `GET /api/volumes/{volumeId}/snapshots` lists metadata only;
- `POST /api/volumes/{volumeId}/snapshots` creates an explicit snapshot; and
- `POST /api/volumes/{volumeId}/snapshots/{snapshotId}/restore` restores it
  only after the Pocket is stopped and the destination is empty.

Snapshot archive paths and volume host paths never appear in API responses.

Before any client transfers bytes, Xallet records a signed, ten-minute
Snapshot Handoff. The handoff binds the snapshot UUID and digest to its source
Computer, target host Computer, and an enabled `nearby.file.receive` endpoint
on a paired or trusted receiver node. It may be inspected or cancelled through:

- `GET` / `POST` `/api/volumes/{volumeId}/snapshots/{snapshotId}/handoffs`; and
- `DELETE` `/api/volumes/{volumeId}/snapshots/{snapshotId}/handoffs/{handoffId}`.

`requested` means only that the control-plane intent is valid and ready for a
Nearby client; it never means the archive was transmitted, imported, or that
the workload may move. After the approved receiver Link peer has verified the
signed handoff and put the bytes in its own private inbox, it submits a signed
receipt to `POST`
`/api/volumes/{volumeId}/snapshots/{snapshotId}/handoffs/{handoffId}/receipt`.
Xallet records the handoff as `received`; that proves receipt by the selected
Link peer, not target-Computer import, restore, or placement. After expiry it
becomes `expired`; cancellation is explicit and becomes `cancelled`. The
intent and receipt carry no archive path, token, credentials, file name, or
file bytes and are audited.

The target Computer's local storage provider then asks its local daemon to
submit a signed generic attestation to the source through
`volume-snapshot-handoff.attest` on the source's certificate-pinned
Node-control RPC endpoint. Only `imported` after `received`, and `restored`
after `imported`, are valid. These attestations bind the source snapshot digest
and receiver receipt to the target Computer key, but carry no local artifact
reference. The narrow HTTP attestation route remains only as a development
fallback when the source has not published Node-control RPC. Neither route
moves or starts a Pocket; a resulting placement change remains an explicit
operation.

After a `restored` attestation, an operator can complete the storage move with
`POST /api/loads/{loadId}/placement/move`:

```json
{
  "targetNodeId": "target-computer-node-uuid",
  "targetVolumeId": "target-volume-uuid",
  "storageHandoffId": "snapshot-handoff-uuid"
}
```

The source Load must be stopped, the target must be the handoff target, and
the handoff must still be unexpired. Xallet verifies that the signed restored
attestation names the target volume UUID and that the source snapshot's
logical volume manifest matches the Pocket Core. The endpoint only records a
new placement revision; it does not start the Load or dispatch to the target.
Call the existing approval-aware `POST /api/loads/{loadId}/placement/dispatch`
after the move when the target should run. A missing, stale, mismatched, or
unsigned proof remains a placement conflict; no empty replacement volume or
automatic relocation is inferred.

Before a target can restore, its paired Link stages the Nearby-received bytes
at the target's fixed Xallet snapshot location and calls `POST`
`/api/volumes/{volumeId}/snapshots/import` with the source snapshot ID,
logical `volumeManifestId`, size, and digest. xalletd independently verifies
the staged archive and requires that logical identity to match the target
volume before admitting it to the stopped local volume. This route accepts no
file path or byte stream.
The target daemon then submits `imported` or `restored` through its local
`handoff-attestations` action. It verifies the source handoff signature and
its own imported snapshot state before using its Computer key to send the
attestation to the source's advertised XSI control endpoint.

An XSI volume can attach to multiple Pockets only when its access policy allows
that topology. A host-scoped directory is not automatically cross-node storage.
Moving a `transferable-local` volume to another host requires the explicit
snapshot handoff, verified target import, and empty stopped-volume restore
described above, followed by the explicit placement-move request. It is not
live replication or automatic failover. `local-durable` and `engine-local` remain
anchored to their Computer (and for `engine-local`, its OCI runtime identity);
placement, guest changes, and failover reject a move across those boundaries
with a conflict rather than creating an empty replacement volume or risking
data loss.
The operator diagnosis distinguishes the contracts: `transferable-local`
reports that an explicit trusted-peer snapshot hand-off is still required;
`local-durable` and `engine-local` report that they are non-portable and need a
new storage binding. Provider-owned `external` storage does not create a local
XSI anchor (though it remains blocked until its provider adapter is present).

The existing logical-volume planner, UUID records, attachment inventory, usage
reporting, safe deletion, lifecycle cleanup, and Docker/Podman mount resolution
form the first XSI implementation.

### Organizer Provisioning and Approval

`kind: package`, `kind: process`, and `kind: capability` are not valid Pocket
Item kinds. Package runtime drivers are rejected. Use a registry-backed
Organizer or `xallet.shell` for explicit, approval-gated Computer changes.

## Pocket Compilation

The canonical authoring format remains service-oriented YAML:

```yaml
name: mixed-runtime-demo

networks:
  services:
    scope: xallet

volumes:
  shared-data:
    driver: xallet-local
    scope: host
    access: shared
    lifecycle: retain

services:
  api:
    image: example/api:1
    replicas: 2
    networks: [services]
    mounts:
      - volume: shared-data
        target: /data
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
    mounts:
      - volume: shared-data
        target: /data
    x-xallet:
      engine:
        pin: podman
```

The planner compiles this definition into three Pockets: two Docker API
Pockets and one Podman worker Pocket. XNI connects all three through the
`services` network and XSI attaches the same UUID-backed host volume under the
declared `shared` policy.

## API Direction

The active Pocket API is read and desired-state oriented:

- `POST /api/pockets` creates a Pocket from either a versioned YAML resource
  (`application/yaml`) or the flat JSON API form (`application/json`)
- `GET /api/pockets`
- `GET /api/pockets/{pocketId}`
- `PUT /api/pockets/{pocketId}` updates a Pocket through either input form
- `GET /api/pockets/{pocketId}/items`
- `GET /api/pockets/{pocketId}/loads`

Application and Pocket operations remain the normal user entry points. The
Pocket API exposes the compiled runtime and gives controllers a stable
reconciliation boundary; clients should not construct engine-native container,
network, or volume IDs.

## Security and Distributed Placement

A Pocket inherits entity authority but receives only the minimum
resources required by its spec:

- remote placement requires a compatible trusted host and Pocket grant;
- resolved secrets remain on the target host;
- XNI endpoint visibility and route use remain policy-controlled;
- XSI attachments validate ownership and access mode before XRI creation;
- every placement, prepare, attach, start, route, detach, stop, and delete
  transition is auditable; and
- replicated desired/observed state uses Pocket UUID and revision. Observed
  Load state includes status, health status, instance count, placement
  revision, and freshness; diagnostic messages, process/VM details, and
  runtime-native IDs remain host-private.

Cross-host replicas are separate Pockets. Failover must not start a replacement
Pocket for stateful storage until leases and XSI consistency rules make that
safe.

## Relationship to Kubernetes

The correspondence is conceptual:

| Xallet | Kubernetes |
| --- | --- |
| Pocket | Pod |
| XRI | CRI |
| XNI | CNI plus parts of Service/Ingress |
| XSI | CSI |
| Xallet host node | Kubernetes Node |
| Pocket controller | kubelet/controllers |
| `.xt` service route | Service DNS and Ingress route |
| entity grants/approvals | RBAC/admission concepts |

Important differences remain:

- Xallet has no kube-apiserver, etcd, kubelet, CNI plugin protocol, or CSI
  plugin protocol.
- Xallet explicitly models heterogeneous OCI engines and personal/entity nodes.
- Xallet owns digital-account identity, grants, approvals, peer routing, and
  local-first execution in addition to container lifecycle.
- Kubernetes can later be an XRI deployment target: Xallet would retain
  Pocket identity and authorization while an adapter creates Kubernetes
  Pods, Deployments, Services, Ingresses, and PVCs.

## Current State and Implementation Sequence

The first Pocket runtime boundary is now active in `xalletd`:

- `POST /api/pockets` accepts either the versioned Pocket YAML resource or the
  existing flat JSON API representation, persists Pocket Items, and
  materializes provider-neutral Load records with independent UUIDs;
- each Load exposes a `LoadSpec` and `LoadObservation`, while provider
  manifests remain internal adapter definitions;
- the reconciler runs Organizer state, then discovers materialized Items and
  routes them to package, OCI, or virtualizer adapters; and
- Item `loadIds` and runtime observations survive persistence and restart.

The completed runtime work includes:

- explicit Go XRI, XNI, and XSI provider contracts wired into Pocket network
  and storage preparation, cleanup, and orphan handling;
- deterministic Item/Load identities that preserve unchanged replicas while
  creating replacement Loads for changed Items;
- replica scale-up and scale-down with stopped retired Loads; and
- registry and Pocket-command Organizer provisioning with explicit approval,
  audit, and post-execution Package verification, without package Loads.
- Organizer Item plugins for Cloudflare Workers and Vercel projects,
  plus a Terraform organizer that can use Terraform provider ecosystems.
- standalone `xallet.plugin.v1` provider plugins for Cloudflare and Vercel,
  selected by Pocket provider intent, with provider defaults kept outside
  xalletd.
- registry-backed plugin manifests, version constraints, host artifact
  selection, checksum verification, and `/api/registry/plugins` discovery.

The distributed runtime slice now has an explicit provider and route boundary:

- runtime inventories publish XRI, XNI, and XSI interface support together
  with provider health and engine capabilities;
- Pocket gateway and distributed-Pocket routes receive durable, revisioned
  route leases containing a portable `.xt` hostname, source/target Computer
  identity, published ports, expiry, and replication events; and
- `GET /api/route-leases` exposes the entity-visible route state for
  diagnostics and peer-aware routing. Clients can filter it by `pocketId`,
  `nodeId`, `hostname`, `status`, or `activeOnly=true`; the same view is available at
  `/api/pockets/{pocketId}/route-leases` and
  `/api/nodes/{nodeId}/route-leases`.
- `GET /api/runtime/providers` presents the flattened, node-scoped provider
  health and XRI/XNI/XSI capability view used for adapter selection. It
  accepts `nodeId`, `providerId`, `health`, and `interface` filters.

The remaining sequence is:

1. Materialize legacy application services through the same Item path as
   distributed Pocket container Items.
2. Extend the peer local-proxy model to portable build contexts, replicas, and
   dependency-readiness without weakening the route/placement boundary.
3. Add storage
   mobility drivers with their explicit security and consistency contracts.
4. Add Windows and Linux platform node-key providers, plus opt-in mDNS
   discovery that creates pairing candidates rather than trust.

### Compatibility boundary

Pocket ID, Item ID, and Load ID are the canonical runtime identities. `/v1`
does not accept or emit `applicationId`; historical Pocket snapshots are
migrated to the canonical identities when loaded. Native engine adapters may
retain private provider labels for cleanup, but the v1 Interface Package
removes them from Pocket, Item, Load, spec, and observation projections.

Historical executable Items recorded as `kind: layer` are inferred from their
bound Package driver and rewritten as Worker, Container, or virtualizer Items.
An old process or scripted Item therefore becomes a Worker rather than keeping
a compatibility kind in the product graph.

The former `/api/applications` resource is retired and returns `410 Gone` with
`/api/pockets` as its replacement. New clients use `/api/pockets` for intent,
`/api/loads` for live runtime state, `/api/runtime/providers` for provider
health and capabilities, and `/api/route-leases` for entity-visible route
ownership.
