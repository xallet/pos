# Computer Availability Catalog

The desktop availability view answers one question: **what can this Computer
provide to a Pocket?** It is not a process monitor and it does not list live
Loads.

```text
Computer
  └─ Organizer
      └─ Manager
          └─ Layer
              └─ Container (created only for a Pocket)
```

- **Computer** is the observed host or guest environment.
- **Organizer** coordinates desired Pocket work. The built-in local Organizer
  coordinates facilities on its Computer; registered integrations such as
  Terraform, Kubernetes, Cloudflare, Vercel, and local virtualizers can add
  Organizer capabilities.
- **Manager** is an installed control surface an Organizer can use, such as a
  package manager, browser manager, display manager, or a virtualizer engine.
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
