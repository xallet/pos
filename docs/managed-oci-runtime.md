# Managed OCI Runtime

Xallet treats Docker, Podman, and Apple Container as host adapters beneath
`xalletd`. Clients submit desired state; they do not own container CLI
lifecycle.

## Registry workloads

Service manifests are YAML files under `registry/services/*.xallet.yaml`.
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
      context: workloads/example-api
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

The current controller is host-scoped. It is therefore closer to a
single-node Kubernetes control plane than a distributed cluster. Entity-node
scheduling will extend this model rather than replacing the workload format.

## Applications

The application API accepts JSON because it is an HTTP API; YAML is the
canonical on-disk registry format.

- `POST /api/applications/plan` validates placement without changing state.
- `POST /api/applications` saves an application.
- `PUT /api/applications/{id}` performs a rolling replacement for running
  services that use application networking and do not bind fixed host ports.
- `PUT /api/applications/{id}/desired` sets `running` or `stopped`.
- `POST /api/applications/{id}/up` and `/down` perform synchronous convergence.
- `GET /api/applications/{id}/instances` returns observed instances.
- `GET /api/applications/{id}/logs/{service}?tail=200` returns service logs.
- `POST /api/applications/{id}/instances/{instance}/exec` executes an argument
  array without a shell.
- `GET /api/applications/{id}/instances/{instance}/stats` returns a metrics
  snapshot when the selected engine supports it.

Applications can declare:

- multiple services and dependency ordering;
- `service_started` and engine-backed `service_healthy` dependencies;
- replicas, with stable replica identities;
- engine pin/prefer/avoid and capability requirements;
- named application networks and service DNS aliases;
- retained or application-lifecycle named volumes;
- CPU, memory, PID, GPU, and host-device constraints;
- environment and file-backed secret references;
- container commands, users, working directories, read-only root filesystems,
  ports, bind mounts, and OCI platforms.

A fixed published host port cannot be attached to multiple replicas. Such a
service must use an application network and a separate ingress or proxy.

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

## Current boundary

Continuous desired-state convergence now applies to registry workloads and
standalone multi-service applications on one Xallet host. Networked services
can roll to a new revision before the previous instances are removed.
Cross-node scheduling, workload migration, ingress/TLS, and rolling replacement
of fixed-host-port services require the next distributed placement and routing
layer; they are not silently emulated by the single-host controller.
