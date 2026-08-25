# Virtual Machine Runtime Roadmap

Status: active implementation  
Owner: `xalletd`

## Objective

Extend the `xalletd` workload model beyond managed processes and managed OCI
containers so a service manifest can declare a full virtual machine as a
runner target. VMs cover isolation and OS-compatibility needs that process and
container runners cannot satisfy: arbitrary guest operating systems, kernel
modules, GUI guest sessions, and clean separation from the host kernel.

`xalletd` must own VM lifecycle the same way it owns container lifecycle today.
Clients submit desired state; the planner selects an eligible hypervisor; the
controller creates, starts, stops, snapshots, and removes VMs; observers report
guest-observed health; reconcilers converge state after host or daemon
restart. Hypervisor CLIs and frameworks are runtime dependencies, not code
copied into `xalletd`.

## Product Boundary

The VM runtime owns:

- a `virtual-machine` runner driver in the service manifest schema;
- hypervisor adapter selection with engine placement (pin/prefer/avoid);
- VM image and disk lifecycle: base image import, disk creation, snapshots;
- VM process supervision, guest reachability, and health observation;
- guest networking and endpoint publication through the existing ingress
  model; and
- placement across trusted Main or Sync peers via the cross-Node placement machinery.

Hypervisor-specific behavior remains replaceable adapters. Supported adapters
in priority order: QEMU, Apple Virtualization framework (`vz`), UTM, Lima, and
the generic `deploy-command` fallback for cloud/remote virtualisers.

## Model

A VM runner is a new driver value alongside `oci` and `process`:

```yaml
runners:
  local:
    driver: virtual-machine
    name: Run Virtual Machine
    action: run
    hypervisor: vz            # vz, qemu, utm, lima, deploy-command
    image: xallet-vm/ubuntu   # base image reference (importable)
    disk: 40G
    cpus: 4
    memory: 8G
    graphics: headless        # headless, vnc, virtio
    snapshot:
      enabled: true
      retention: 5
    health:
      guest: ssh             # none, ssh, qemu-agent, tcp
      intervalSeconds: 15
    endpoints:
      ssh:
        capability: vm.ssh
        target: 22
        published: 22
        protocol: tcp
        visibility: entity
```

The `virtual-machine` driver introduces new schema fields
(`hypervisor`, `image`, `disk`, `graphics`, `snapshot`, guest health) without
changing the existing `oci` or `process` runners. Shared fields such as
`resources`, `env`, `volumes`, `endpoints`, `engine` placement, `restart`,
and `secrets` are reused as-is so planning and supervision stay uniform.

## Delivery Order

### Milestone 1: Schema and planning

Status: implemented

Represent VM runners in the manifest schema and planner without executing
anything yet.

Deliverables:

- add `virtual-machine` driver definition to `registry/schemas/xallet-service.schema.json`;
- add `hypervisor`, `image`, `disk`, `graphics`, `snapshot`, and guest-health
  runner fields;
- reject unsupported hypervisor/field combinations during planning, not after
  partial provisioning;
- publish a `vm` capability and hypervisor inventory so planners can match
  service requirements to hosts; and
- extend `@xallet/runtime-core` types to compile the new manifest shape.

Acceptance:

- a VM manifest validates against the schema and loads in the registry;
- unsupported hypervisor combinations fail with an explicit planning message;
- catalog and inventory tests cover the new fields; and
- `npm --workspace @xallet/runtime-core run compile` and
  `go test ./internal/runtime ./cmd/xalletd` pass.

### Milestone 2: Hypervisor adapter contract and QEMU lifecycle

Status: in progress

Land the runtime model: a hypervisor adapter contract plus the first concrete
adapter (QEMU), supervised through the existing `xalletd` workload lifecycle.

Deliverables:

- a `VirtualMachineManager` adapter contract and a per-hypervisor registry;
- a QEMU manager that boots a guest image, supervises the guest process, and
  stops it with graceful-then-forced teardown;
- VM start, stop, duplicate-start, unexpected-exit, and restart reconciliation
  mirroring managed processes;
- persisted `virtualMachine` state (pid, identity, hypervisor, image, disk)
  recovered after `xalletd` restart;
- unsupported or unavailable hypervisors fail with an explicit status message;
- guest stdout/stderr streamed into workload logs; and
- runtime-core catalog mapping and manifest validation tests.

Acceptance:

- a VM workload reaches `running` from the headless API; duplicate start does
  not create a second VM;
- `POST /api/workloads/{id}/stop` tears down the guest;
- an unexpected guest exit becomes visible through status and logs;
- persisted VM state is recovered after restart; and
- unit tests cover start, stop, duplicate start, exit, and persisted recovery.

Implemented in the current slice:

- `VirtualMachineManager`/`VirtualMachine` contract and QEMU adapter
  (`backend/internal/runtime/virtual_machine.go`);
- supervised VM start/stop/monitor with health hooks and restart scheduling;
- `virtualMachine` state persistence and post-restart recovery;
- explicit `unsupported` status for missing/unavailable hypervisor adapters;
- runtime-core `virtual-machine` driver mapping; and
- schema, planning, and lifecycle tests.

Remaining in this milestone:

- per-workload qcow2 disk creation through the selected virtualizer Organizer
  Package;
- guest-health probing (TCP/SSH) wired to the `guestHealth` manifest field;
- graceful guest powerdown through the QEMU QMP monitor instead of SIGTERM;
- endpoint publication through the existing entity ingress model.

### Milestone 3: Disk, guest health, snapshots, and deploy fallback

Status: in progress

Add operational VM primitives and remote-virtualiser support. The Apple `vz`
adapter remains the final, cgo-bound piece.

Deliverables:

- per-workload qcow2 disk provisioning via the typed virtualizer Organizer
  contract, idempotent across restarts and reused under the runtime disk tree;
- guest user-mode networking with per-endpoint host forwarding;
- guest health probing (TCP/SSH round-trip) that drives `healthy`/
  `unhealthy` workload status;
- VM snapshots with configurable retention: create, list, and restore through
  `xallet.virtualizer.v1`, exposed through the workload API;
- `graphics: vnc` and `virtio` display support for interactive guest sessions;
- a generic `deploy-command` fallback for remote virtualisers (cloud VMs,
  WSL/UTM CLI, Lima), before provider-specific drivers; and
- a `vz` adapter for macOS using a Virtualization.framework binding, reusing
  the same runner contract as QEMU.

Acceptance:

- a VM manifest runs on macOS via `vz` from the headless API;
- snapshots are created, listed, and restored without duplicate resources;
- guest health drives `healthy`/`unhealthy` workload status; and
- remote virtualiser targets execute through `deploy-command` idempotently.

Implemented in the current slice:

- typed virtualizer Organizer disk operations: idempotent qcow2/raw
  provisioning, inspection, resize/delete, and snapshot actions with the
  resolved disk path persisted in VM state;
- `qemuNetArgs`: user-mode networking with `hostfwd` for declared endpoints;
- `probeVMGuest`/`guestHealthAddress` wired into `reconcileVirtualMachine` to
  drive guest `healthy`/`unhealthy`/`not-configured` status;
- Package-owned snapshot create/list/restore with retention pruning, plus
  `/api/workloads/{id}/vm-snapshots` API;
- `deploy-command` hypervisor fallback executing a one-shot virtualiser
  command (e.g. `limactl`, UTM CLI);
- restart-safe restore: restoring requires the VM to be stopped; and
- graceful QEMU powerdown: a QMP monitor socket is added when a runtime
  directory is set, and `Stop` asks the guest to shut down before falling back
  to the managed-process stop path;
- `utm` external adapter: routes through a one-shot `utmctl` command (boot/stop
  synthesized when the manifest does not pin one), switchable via advanced
  configuration;
- `vz` adapter: an in-process Apple Virtualization.framework binding
  (`darwin && cgo` build tag) that validates and boots a Linux kernel with a
  raw disk, NAT networking, and a serial console through the shared
  `VirtualMachineManager` contract; and
- advanced-configuration switch: `ConfigureVMAdapters` + `XALLET_VM_ADAPTERS`
  selects which backends are registered per host (`qemu,vz` by default, `utm`/
  `deploy-command` as external one-shot drivers).

Remaining in this milestone:

Known limitations, tracked here so they are not lost:

- live snapshot of a running guest is not implemented (QEMU snapshot restore is
  gated on a stopped VM); raw disks (vz) have no snapshot support at all;
- the `vz` adapter cannot be verified end-to-end here: it requires the
  `com.apple.security.virtualization` entitlement and a signed binary, and only
  boots a kernel+initrd with a raw disk (no whole-appliance image); the
  provisioned disk is created raw so it attaches, and vz guests have no
  reattachable PID — after a daemon restart they boot fresh;
- `VZManager.Available()` reports true on any darwin+cgo build even without the
  entitlement; the entitlement is only surfaced at VM creation, so the
  reconciler may report `available` and then fail to boot;
- the framework boot is synchronous and can't be aborted mid-way; a cancelled
  `Start` best-effort stops the VM rather than letting an untracked guest boot.

### Milestone 4: Cross-host VM placement and guest identity

Status: not started

Make VMs first-class citizens of the entity node graph.

Deliverables:

- publish per-host hypervisor inventory and VM capacity alongside engine
  inventory;
- deterministic selection of a trusted compatible host and hypervisor;
- signed, idempotent remote VM start/stop/snapshot commands;
- guest identity and attestation recorded on the node (image digest, boot
  state, last known network address);
- entity-scoped routes to guest endpoints with explicit grants; and
- leases and stale-host failover for VM workloads matching workload leases.

Acceptance:

- one VM workload can place across trusted device and remote hosts;
- coordinator failover does not duplicate VM instances; and
- every VM lifecycle and snapshot mutation is auditable.

### Milestone 5: Operator surface and hardening

Status: not started

Complete the operator and reliability story.

Deliverables:

- CLI/API commands for VM power, snapshots, console, and guest logs;
- disk capacity and image cache management;
- startup deadline and health-condition configuration beyond the current
  threshold;
- bounded parallel VM probing for large catalogs; and
- documentation for the `virtual-machine` driver with adapter comparison.

Acceptance:

- an operator can plan, boot, inspect, snapshot, console, and remove a VM
  without a UI; and
- hypervisor differences remain explicit in the plan and audit trail.

## Operator Surface

HTTP remains the authoritative interface. VM operations use the same
workload endpoints as processes and containers:

```text
xallet workload start <id>
xallet workload stop <id>
xallet workload logs <id>
xallet vm snapshot <id> [name]
xallet vm restore <id> <snapshot>
xallet vm console <id>
```

The CLI must not introduce behavior unavailable to other API clients.

## Safety Rules

- Never log secret values or persist them in VM plans or audit records.
- Never execute shell strings for VM runners; use a binary and argument
  vector or the adapter contract.
- Stop and tear down only the VM process group owned by Xallet.
- Do not silently approximate unsupported networking, display, or isolation
  behavior; report it in the plan message.
- Keep snapshot, restore, and removal operations idempotent.
- Require explicit trust, grants, and capability matching for remote VM
  execution.
- Preserve audit history by disabling configuration rather than deleting it.

## Current Implementation Slice

Milestones 1 and 2 are implemented: the `virtual-machine` runner is defined in
the manifest schema, mapped in `@xallet/runtime-core`, validated and planned by
the catalog, and supervised end-to-end by `xalletd` through the QEMU adapter
with persisted state and restart recovery. Milestone 3 adds qcow2 disk
provisioning, guest networking and guest-health probing, snapshot
create/list/restore with retention, the QMP graceful powerdown, the external
`utm` adapter, and the in-process `vz` (Virtualization.framework) adapter,
selectable per host through the `XALLET_VM_ADAPTERS` advanced-configuration
switch. A sample manifest (`infra/registry/services/vm-benign-linux.xallet.yaml`)
exercises the VM runner shape and is verified by a catalog test. Existing
process and OCI supervision, health, leases, and cross-host placement remain
the foundation; the VM runtime reuses their contracts instead of adding a
parallel control plane. The remaining work is live snapshotting of running
guests and a full vz boot verification against a signed, entitled macOS
binary.
