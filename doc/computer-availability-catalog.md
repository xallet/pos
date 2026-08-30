# Computer Availability Catalog

The desktop availability view answers one question: **what can this Computer
provide to a Pocket?** It is not a process monitor and it does not list live
Loads.

```text
Computer
  ├─ Packages
  │   ├─ Organizer
  │   ├─ Manager
  │   ├─ Builder
  │   ├─ Worker
  │   └─ Containers (created only for a Pocket)
  └─ Packets
      ├─ Volumes
      ├─ Networks
      └─ Peripherals
```

- **Computer** is the observed host or guest environment.
- **Package** is every observed software unit. A Package has one or more roles:
  Organizer, Manager, Builder, or Worker.
- **Organizer** Packages coordinate the execution environment. **Manager**
  Packages install, supervise, host, or control software. **Builder** Packages
  supply runtimes and execution engines. **Worker** Packages describe software
  that performs active work.
- **Container** is materialized only when a Pocket asks for it. Its live state
  belongs to a Load/monitoring view, never the availability catalog. It is a
  Manager-created isolation boundary, not a Package role.
- **Packet** is an observed non-software unit available to work. Volumes,
  Networks, and Peripherals are Packet kinds; Packets have no Package role.

Engines and runtimes are observed through their Packages. For example, Docker
is a Manager Package that creates Containers. A virtualizer is an Organizer
Package: it coordinates a virtual Computer and delegates the native execution
mechanics to the selected Organizer Package boundary.

The current host inventory retains engine and virtualizer evidence internally
for safe placement and reconciliation. The desktop and `/v1` Computer software
projection intentionally keep provider-native plumbing out of product views.
