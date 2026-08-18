# Computer Runtime Streamlining Plan

Status: proposed implementation plan. It follows
[Computer Runtime Model](computer-runtime-model.md) and is intentionally
sequenced so existing Pocket and OCI behaviour remains testable throughout the
development-phase migration.

## Outcome

Make the Computer the single observed runtime graph:

```text
Computer
  ├─ Xallet Runtime → Organizers
  ├─ Managers
  ├─ Layers
  └─ Containers
```

Registry Services describe reusable behaviour. Pocket Items declare portable
intent. Local Organizers execute on a Computer, select its Managers, and
produce verified Layers or Containers.

## Current Mismatches to Correct

- `HostRuntimeInventory` splits engines, managers, layers, packages, display,
  and Computer fields across several parallel top-level collections. The API
  view does not yet expose one explicit Computer graph.
- OCI engines are recorded separately from Layers, even though the desired
  model treats each engine as an `oci.containers` runtime Layer.
- `PocketSetup` embeds Manager/package preparation in a Pocket. That makes
  portable Pocket intent carry host-provisioning detail.
- Documentation still describes an Organizer as a Load in places, although the
  current code has begun treating organizer Items as State-producing control
  work.
- Pocket Item kinds mix desired role (`organizer`) with implementation
  foundations (`layer`, `container`, `virtualizer`) without consistently
  resolving them through a registry Service and a selected Computer Manager.

## Phase 1 — Establish the Computer Graph

1. Define one versioned Computer inventory view containing `managers`,
   `layers`, `containers`, and typed relationships. Keep the existing database
   representation internally during this phase, but have the public Computer
   view derive from one graph.
2. Give every Manager a stable ID, type, product identity, availability, and
   privacy-safe version/capability metadata. Virtualizer Managers also declare
   guest creation, lifecycle, and delegated execution capability.
3. Add relationship records: `provides` (Manager → Layer), `creates` (Manager
   → Container), `uses` (Container → OCI Layer), and `creates-computer`
   (Virtualizer Manager → guest Computer), plus `controls-computer` for the
   parent-owned guest execution relationship.
4. Convert Docker, Podman, Apple Container, and containerd discovery into OCI
   runtime Layers with stable runtime IDs. Keep engine-specific adapter
   details internal to XRI.
5. Represent Docker Desktop, OrbStack, and WSL as Virtualizer Managers when
   they provide a guest environment. A product may expose both virtualizer and
   OCI runtime-Layer facets, linked by product identity rather than duplicated
   as unrelated software.
6. Discover the Containers created through each OCI runtime Layer and expose only
   Xallet-managed identity/state plus safe engine metadata; never import
   unrelated container secrets or environment values.

**Acceptance:** `GET /api/nodes/{nodeId}` shows a coherent Computer graph in
which a Manager's provided Layers and managed Containers can be followed
without consulting unrelated response collections.

## Phase 2 — Make Manager-to-Layer Resolution Explicit

1. Normalize existing interpreter/compiler observations as Runtime Layers with
   `providedByManagerId` where known.
2. Make installer selection return a typed Manager selection and a Layer
   requirement, not a package command stored in Pocket YAML.
3. Treat `oci.containers` and `virtualization.*` as platform Layers. A
   Container must name its selected OCI Layer in observed runtime state.
4. Keep browser installation as a Browser Manager; retain paired browser
   contexts as live, privacy-safe attachments to that Manager rather than
   turning them into portable Layers or containers.
5. Standardize stale/unavailable Manager and Layer states so they block work
   with a reason rather than causing a restart loop.

**Acceptance:** an explanation query can answer “which Manager supplies the
required Layer, and why is it currently usable or blocked?” for Python and an
OCI workload.

## Phase 3 — Replace Legacy Pocket Setup with Organizer Provisioning — implemented

1. `spec.setup.managers` and its package command recipes have been removed
   from Pocket inputs, YAML parsing, JSON schema, persistence views, and
   reconciliation. Because Xallet is in development, no compatibility alias
   is retained.
2. Support two explicit Organizer provisioning modes:
   - **registry-backed:** an organizer Item references a Service such as
     `xallet.layer-installer`, which supplies trusted runners; and
   - **Pocket-owned commands:** an organizer Item declares reviewed,
     platform-specific shell commands and the Layer/Container result it expects
     to verify.
3. Require explicit approval before either mode changes a Computer. Command
   selection, shell, platform, selected Manager, output, and verification must
   be recorded in audit state.
4. Record the active Organizer's selected Computer, selected Manager, planned
   operation, approval, audit events, and resulting Layer observations.
5. Ensure organizer Items produce durable Item State only. They must not be
   represented as a container or generic executable instance merely to obtain
   lifecycle tracking.

The first implementation supports the `xallet.shell` Organizer with
`configuration.commands` and `configuration.verify.layers`. It selects the
declared shell execution variant (and, optionally, an explicitly named
Manager), requires approval,
audits execution, refreshes Computer inventory, and verifies the requested
Layers. Extending command Organizers to verify Container outcomes is deferred
until typed Container ownership is added to the Computer graph.

**Acceptance:** a Pocket can request a missing Python Layer either through a
registry Service or through explicit approved platform commands. In both cases
Xallet selects an eligible local Manager and verifies the Layer afterward.

## Phase 4 — Resolve Pocket Items through Services and Computers — in progress

1. Require every edge Pocket Item to reference a registry Service or a
   first-class built-in Service contract. Item kind describes desired behaviour,
   while the Service owns runners and supported Manager types.
2. Keep Core Pocket Items (network, storage, display) as portable desired
   foundations. Their runtime providers resolve to the selected Computer and
   produce State; they never become ad-hoc Manager definitions.
3. For container Items, require a compatible `oci.containers` Layer on the
   selected Computer before materialization. Record the selected OCI Layer and
   runtime identity in observed runtime state. **Implemented for local OCI
   compositions:** the planner selects its engine, then Xallet resolves
   `Computer → OCI runtime Layer → engine adapter` and stores that trail at
   `item.runtime.container`. A missing engine or Layer leaves the
   Item and any existing Load `blocked`; it does not start a replacement or
   restart loop.
4. For virtualized execution, select a Virtualizer Manager, create/observe a
   guest Computer, then resolve the guest's OCI runtime Layer normally.
   **Implemented as the guest-Computer foundation:** Xallet observes QEMU,
   Apple Virtualization, Lima, UTM, OrbStack, or WSL where available as
   Virtualizer Managers and records a running VM as a privacy-safe guest
   Computer with a `creates-computer` relationship. A guest becomes usable for
   OCI resolution only after it is explicitly bound to its own trusted
   `xalletd` host node; Xallet then resolves that guest node's published OCI
   Layer. **Implemented:** an OCI placement may name the guest
   Computer, which pins its target to that bound host and persists the guest
   identifier with the placement. The normal signed, approval-gated remote-load
   delivery then carries that guest identifier and rejects a command that does
   not match the current placement. This controls the guest's own `xalletd`,
   rather than pretending the parent process can control the guest OCI daemon
   directly.
   **Implemented guest admission:** a running unbound guest gets a short-lived
   host-only bootstrap; its `xalletd` signs a one-time pairing claim, is bound
   and promoted to a trusted guest host by the parent, then returns its signed
   Computer/OCI inventory. The portable manifest carries no bootstrap secret.
5. For browser use, retain explicit context selection and approval on the
   Browser Manager. A browser context is external user context, not a
   container, virtualizer, or generic Layer.

**Acceptance:** the same Pocket Service intent can run through Podman on Linux,
Docker Desktop on macOS, or a guest Computer without changing the Pocket YAML.

## Phase 5 — APIs, Audit, and Reconciliation

1. Make Computer inventory and its graph the authoritative placement input for
   organizers and Pocket reconciliation.
2. Add an API view for an Item's resolution trail: selected Computer, Manager,
   required Layer, approval status, and safe reason if unavailable.
3. Wake reconciliation on Manager availability, Layer verification, container
   changes, guest Computer availability, and browser-context heartbeat events.
4. Audit Manager-changing operations and all organizer decisions. Preserve
   existing grants and approvals; Manager availability never grants authority.
5. Leave the desktop UI out of this migration; complete API and test coverage
   first.

## Migration and Verification

1. Update `doc/node-runtime-architecture.md` and
   `doc/pockets-runtime-interfaces.md` to link to and conform with the Computer
   Runtime Model. Remove contradictory references to Organizer Loads and
   Pocket-embedded package managers.
2. The Pocket JSON schema and YAML examples exclude the removed
   development-only `spec.setup` shape; retain no compatibility alias.
3. Add table-driven tests for manager discovery/relationships, OCI Layer
   resolution, virtualizer-to-guest relationships, provisioning approval,
   privacy redaction, and container runtime-Layer ownership.
4. Run `npm --workspace @xallet/runtime-core run compile` and
   `cd backend && go test ./internal/runtime ./xalletd` for each phase. Run a
   real managed OCI Pocket through Docker and Podman when both are available.

## Non-goals

- Do not call OCI image filesystem components Xallet Layers.
- Do not turn browser profiles, accounts, permissions, or private browser
  context into Computer inventory or portable Pocket YAML.
- Do not introduce Kubernetes CRI/CNI/CSI compatibility claims.
- Do not redesign the desktop UI in this work.
