# Computer Availability Catalog

The desktop availability view answers one question: **what can this Computer
provide to a Pocket?** It is not a process monitor and it does not list live
Loads.

```text
Computer
  ├─ Xallet local Organizer
  │   └─ Manager
  │       └─ Layer
  │           └─ Container (created only for a Pocket)
  └─ Additional Organizers
      └─ local virtualizer or provider integration
```

- **Computer** is the observed host or guest environment.
- **Organizer** coordinates desired Pocket work. The built-in local Organizer
  coordinates its Computer's software Managers. Terraform, Kubernetes,
  Cloudflare, Vercel, and local virtualizers are additional Organizers: they
  are alternative ways to arrange a Pocket, not duplicate Layers.
- **Manager** is an installed control surface the local Organizer can use,
  such as a package manager, browser manager, or display manager. Its verified
  Package/Image Layers appear beneath it in the catalog.
- **Layer** is reusable software material. A product-facing Layer is either a
  **Package Layer** verified from installed software or an **Image Layer**
  registered for container use.
- **Container** is materialized only when a Pocket asks for it. Its live state
  belongs to a Load/monitoring view, never the availability catalog.

Engines and runtimes are implementation details attached to their Organizer,
Manager, or Layer. For example, Docker's engine is used to create a Container;
it is not itself a user-facing Layer. Likewise, a virtualizer's execution
foundation is placement evidence, not a second “Virtualization Layer” beside
the virtualizer a user already sees as an Organizer.

The current host inventory retains engine and virtualizer evidence internally
for safe placement and reconciliation. The desktop and `/v1` Computer software
projection intentionally exclude that plumbing from their Layer lists.
