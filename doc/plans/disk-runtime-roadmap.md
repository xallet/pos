# Disk Runtime Roadmap

Xallet manages display environments today. This roadmap makes **disks** a
first-class control-plane resource in the same way — Xallet owns the identity,
lifecycle, placement, format, snapshots, usage, security, and audit of durable
storage attached to workloads.

## Status conventions

- `[ ]` not started
- `[~]` in progress or partially implemented
- `[x]` implemented and verified

An item is complete only when its control-plane contract, runtime adapter,
capability reporting, tests, security behavior, and operator documentation are
all complete. Configuration alone is not evidence that a capability is
available; effective capabilities require runtime observation or an active
probe.

## Goal

Xallet provides and governs disks. A disk is durable storage attached to a
workload — a VM block image, an OCI named volume, or a host directory. Xallet
owns provisioning, formatting, placement, sizing/quota, snapshots, backups,
usage accounting, encryption, grants, and audit, mirroring how it owns display
environments.

Xallet owns the ability to create, resize, attach, detach, snapshot, restore,
back up, and remove disks and to account for their usage. The filesystem,
engine, and data layout come from registry workloads or an explicit disk
adapter; Xallet does not hardcode a particular storage backend.

## Runtime model

A disk is composed from independent packages (mirrors the display plan's surface
packages):

| Package | Responsibility | Examples |
| --- | --- | --- |
| Placement | Where the disk lives and who supervises it | host directory, OCI named volume, VM block image, remote/cloud drive mount |
| Format | Data and filesystem layout | raw, qcow2, ext4, xfs, zfs, directory bind, FUSE/WebDAV view |
| Lifecycle | Provision → ready → attached → released → failed | create, resize, mount, unmount, attach, detach, teardown, prune |
| Source | Where the initial data comes from | scratch, snapshot restore, base-image copy, live cloud drive |
| Snapshot / Backup | Durable point-in-time copies | qemu-img snapshot, LVM snapshot, cloud snapshot, tar archive |
| Transport | How a consumer reaches the disk | block device, filesystem mount, bind path, NBD/iSCSI, FUSE/WebDAV mount |
| Quota / Usage | Size limits and used bytes | sparse accounting, hard quota, provider-reported drive capacity |
| Security | Encryption, sealing, access control | LUKS/DM-crypt, native VM encryption, provider OAuth/token, per-entity grants |
| Audit | Accountable history | provision/attach/detach/mount/remove events |

These packages are capability-driven. A request must fail clearly when the
selected placement or format cannot satisfy a requested package (for example,
requesting snapshots on a raw disk whose adapter does not support them, or
block-level resize on a remote drive that only exposes files).

## Remote drives at the account boundary

NetDrive-style capability: an entity's **storage provider accounts** (Google
Drive, Dropbox, Box, S3, OneDrive, etc.) are managed as **drives** on the entity
account boundary — next to other provider accounts Xallet already links. A drive
is a live, provider-backed folder plus its auth (token stored via registry
`secrets`), capacity, and capability set.

Any drive can then be **picked as a disk** for packages (host processes),
containers (OCI), and virtualisers (VM), independent of workload kind:

```
Drive (entity account boundary)
  ├─ provider account link + auth (registry secrets)
  ├─ live remote folder / capacity / capability set
  └─ selected as a Disk backing for:
       host  → mounted as a local drive for a process/package
       oci   → mounted into a container (volume, e.g. WebDAV/FUSE)
       vm    → attached to a guest (e.g. as a virtio/9p/network share)
```

Mounting is an adapter, not Xallet core: an `rclone`/WebDAV/FUSE or a
provider-specific mount workload from the registry turns a drive reference into
a mount point. Cloud providers go through the generic `deploy-command` driver
unless a provider-specific adapter is truly needed, keeping runner keys as
dynamic host targets (consistent with AGENTS.md). A drive selected as a disk is
authorized by an explicit grant, never silently auto-attached.

## Control-plane contract

A unified `Disk` resource replaces the currently scattered volume and VM-disk
handling with one governed type:

```
Disk {
  id            // stable control-plane id
  entityId      // owning entity
  name          // stable lowercase id used by adapters
  size          // requested size, e.g. "40G" (may match a drive's capacity)
  format        // raw | qcow2 | directory | drive | <adapter format>
  placement     // host | oci | vm | drive
  source        // scratch | snapshot:<snap> | image:<ref> | restore | drive:<driveId>
  driveId       // when a remote/cloud Drive backs this disk
  status        // planned | ready | attached | released | failed
  hostPath / ref// resolved backing location or mount point
  engineId      // engine/runner target when relevant
  encryption    // opaque flag + key reference (registry secrets)
  snapshotRetention
  attachments   // [{instanceId, serviceId, engineId, target, readOnly, attachedAt}]
  usageBytes / usageAvailable
  lastError
  created/updated
}
```

`Drive` is modeled alongside the entity account boundary:

```
Drive {
  id, entityId, provider     // provider account link
  name, rootFolder
  secretRef                   // OAuth/token via registry secrets
  capacityBytes / usedBytes   // provider-reported, when available
  capabilities                // rw, readOnly, snapshot, resize, per-workload-kind
  status / lastError / audited
}
```

The disk API gains a `source` that can point at a drive, and drive mounts are
surfaced as disk attachments exactly like host/oci/vm placements.

Control-plane API: `/api/disks` (list/create/resize/remove) and
`/api/disks/{id}/snapshots` (create/list/restore/prune). The existing
`/api/volumes` and `/api/workloads/{id}/vm-snapshots` endpoints become views
onto this unified resource so nothing that operates today regresses.

## Consolidation map (what already exists)

Existing pieces fold into the disk plan rather than remaining parallel
mechanisms:

| Existing | Today | Becomes |
| --- | --- | --- |
| `ApplicationVolume` (`application_volume.go`) | OCI container volumes, status lifecycle, `/api/volumes` | the `oci` placement adapter of `Disk` |
| `vmDiskFormat` and the virtualizer disk contract | qcow2 for QEMU, raw for vz, `vm-disk.img` | the `vm` placement adapter (provision + format) |
| `xallet.virtualizer.v1` snapshot operations | qemu-img snapshot of a VM disk | the snapshot capability on `vm`-backed disks |
| `VirtualMachineState.Disk` | per-workload VM disk persisted in state | disk attachment record on the VM workload |
| provider storage accounts | entity/provider links exist at the account boundary | the `drive` account resource + mount adapter |

## D0: consolidation gate

Before richer disk work, prove the unified resource can represent both
existing backends without behavior regressions.

- [x] Retain `ApplicationVolume` and VM-disk behavior end to end in the current
      runtime (no regressions from VM work).
- [x] Add a unified `Disk` record and API (`/api/disks`, `/api/disks/{id}`,
      `/api/disks/{id}/snapshots`) with a `vm` placement adapter that delegates
      qemu-img provisioning and snapshot primitives to the selected virtualizer
      Organizer Package; persisted in the store with restart recovery.
- [x] Map `ApplicationVolume` and VM workloads' disks into `Disk` records as
      read-only views (existing `/api/volumes` and `/api/vm-snapshots` remain
      the operative endpoints for now); verified they reload after a daemon
      restart.

Acceptance: an OCI volume and a VM disk are both observable as `Disk` records
and both continue to attach to their workloads after a daemon restart.

## D1: lifecycle and placement

- [x] Provision, attach, detach, and resize/remove for the `vm` placement
      (the virtualizer Organizer Package owns qcow2 and qemu-img semantics).
- [x] Attach/detach a managed disk to a VM workload so the guest boots the
      attached image instead of a fresh per-workload disk (refused while the
      workload runs).
- [x] Provision `host` (directory) and `oci` (directory) placement disks with
      real backing at create time; usage reported via statfs (host/oci) and
      typed Package-owned disk info (vm).
- [x] Attach adapters wire disks into running workloads: vm → guest boots the
      attached image; host → injected as `XALLET_DISK_<NAME>` process env; oci →
      bind volume at the attachment target plus the same env hint. Placement↔
      workload-kind matching refuses cross-kind attaches.
- [ ] Grant-based attachment matching (entity route/endpoint grants to decide
      which workloads may attach a disk and with what read-only policy).

Acceptance: a disk can be provisioned on each placement, attached to a running
workload, detached, and removed; requesting an unsupported package fails with an
explicit message rather than approximating it.

## D2: snapshots, restore, retention

- [ ] Common snapshot contract on `vm` disks (create/list/restore/prune with
      retention) reusing the qemu-img work.
- [ ] Raw-backed disks report snapshots as `unsupported` rather than faking it.
- [ ] Restore gated on the target workload being stopped (no live mutation of a
      backing file), consistent with the current VM gating.
- [ ] Snapshot copy-on-write and a base-image copy source for `vm` disks.

Acceptance: snapshots are created, listed, restored, and pruned without
duplicate resources; restore is refused while the disk is attached to a running
workload.

## D3: usage, quota, encryption

- [x] Reports of used vs available bytes per disk where the selected Package or
      kernel filesystem can observe them (typed qemu-img info for `vm`,
      filesystem `statfs` for `host`/`oci`),
      surfaced through `Disk.usageBytes`/`usageAvailable` and tested across
      host and volume lifecycle.
- [ ] Hard quota enforcement at provision time and `projected-usage` warnings.
- [ ] Encryption for `vm` disks (LUKS/DM-crypt) with keys referenced through
      registry `secrets` metadata; never log or persist plaintext keys.
- [ ] Per-entity access scoping so a disk is only attachable under an explicit
      grant.

Acceptance: usage is observable for capable adapters, quotas are enforced,
encrypted VM disks mount only with the correct key reference, and no secret is
logged or committed.

## D3.5: remote/cloud drive mounting (NetDrive capability)

A `drive` placement so an entity's provider storage accounts can be live-mounted
as disks for packages, containers, and virtualisers.

- [x] `Drive` account-package resource: list/link a storage provider account
      (Google Drive, Dropbox, Box, S3, OneDrive, ...) with provider +
      providerAccountId (aligned with the routing model), secretRef, rootFolder,
      capability flags, and persisted status; `/api/drives` CRUD.
- [x] A drive is pickable as a disk: `CreateDiskFromDrive` produces a
      `placement: drive` Disk backed by the drive (uses the drive's provider +
      root folder), with a synthesized rclone-style mount command surfaced
      through `DriveDiskMountCommand`; deleting an in-use drive is refused.
- [x] Mount adapter actually mounts the drive at the disk's host path: a
      binary + arg-vector `rclone`/WebDAV-style driver (`defaultDriveMountAdapter`)
      supervises the mount as a managed process (`POST /api/disks/{id}/mount`,
      `POST /api/disks/{id}/unmount`), persisted `DriveMountRecord` restores
      after restart, and mount/unmount are audit events.
- [x] A drive disk is selectable for `host` (process) and `oci` (container
      volume) placements once mounted: process workloads get
      `XALLET_DISK_<NAME>` env injection and OCI workloads get a bind volume at
      the attachment target, both driven from the mounted host path.
- [~] `vm` guest-share attachment of a drive-backed disk: currently refused
      explicitly (`ErrDiskUnsupported`); a 9p/virtiofs/WebDAV share adapter is
      a later milestone.
- [x] Mounting never happens automatically and requires an active mount before
      the disk can be attached, so a bare drive reference is never attached;
      mount/unmount are recorded through `auditDriveMount` and the grant that
      authorized the mount is captured on the `DriveMountRecord`.
- [ ] Mounting enforces a required grant id at mount time (today the `grantId`
      is recorded and audited but not validated against the entity grant
      registry).
- [ ] Snapshot/backup of a drive-backed disk uses the provider's native snapshot
      or an archive copy, reported `unsupported` when unavailable.

Acceptance: a linked storage account is visible as a drive at the entity package,
can be mounted as a disk for a process, a container, and a VM without provider
code in Xallet core, and every mount is granted and audited.

## D4: cross-host and entity placement

- [ ] Disks join the entity node graph with stable disk ids, placement,
      capabilities, trust level, sync cursors, and audit events.
- [ ] Deterministic selection of a trusted host + adapter for a requested disk
      (mirror engine/VM placement).
- [ ] Signed, idempotent remote create/resize/snapshot commands.
- [ ] Leases and stale-host failover for disks matching workload leases.

Acceptance: one disk can be placed across trusted device and remote hosts;
failover does not duplicate disk data; every disk mutation is auditable.

## D5: operator surface and hardening

- [ ] CLI/API commands for disk power, resize, snapshots, backup/restore, and
      usage.
- [ ] Garbage collection of orphaned backing files and pruned snapshots.
- [ ] Live snapshot of a running guest (block-level) where the adapter allows.
- [ ] Backup archive driver (tar / cloud object) with audited restore.

Acceptance: operators can inspect and manage disks through the API/CLI;
orphaned storage is reclaimed; backups restore on the same or a new host.

## Security rules

- Never log or persist secret values or encryption keys.
- Never execute shell strings for disks; use a binary and argument vector or an
  adapter contract (`strings.Fields`-split commands, never raw shell).
- Create, attach, snapshot, restore, and remove operations must be idempotent.
- Require explicit trust, grants, and capability matching before attaching a
  disk to a workload or a cross-host target.
- Do not silently approximate unsupported format/placement/encryption behavior;
  report it in the disk plan message.
- Preserve audit history by disabling a disk configuration rather than deleting
  audit records.

## Explicitly out of scope

- Reintroducing Postgres, Redis, or the removed migration code as storage
  backends (per repository guidance).
- Xallet acting as a general object store or application-level database; disks
  are durable storage attachments for workloads.
- Hardcoding a single storage vendor; cloud disks go through the generic
  `deploy-command` driver unless a provider-specific adapter is truly needed,
  and new providers keep runner keys as dynamic host targets.
