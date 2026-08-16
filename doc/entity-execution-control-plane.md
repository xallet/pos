# Xallet Entity Execution Control Plane

## Purpose

Xallet is an entity-centered execution and control plane. It manages the
environment required to run digital capabilities for an entity, from managers,
execution layers, virtualizers, and containers through live Loads, provider
sessions, permissions, and authorized actions.

An entity may be a person, company, team, household, agent, or organization.
The entity owns the policy, identities, accounts, grants, routes, Pockets,
and audit history. Nodes and runtimes are execution resources that serve the
entity.

## The layered model

Xallet incorporates the useful philosophies of several infrastructure systems,
but applies them to an entity's complete digital environment:

| Layer | Reference philosophy | Xallet responsibility |
| --- | --- | --- |
| Desired state | Terraform | Declare the entity, nodes, accounts, Pockets, routes, grants, and target runtime state |
| Configuration and actions | Ansible | Perform explicit setup, pairing, installation, repair, and migration tasks |
| Reconciliation | Puppet | Detect and correct drift in policy, capabilities, sessions, routes, and Load state |
| Runtime orchestration | Kubernetes | Place, start, stop, restart, route, health-check, and recover Loads and their providers |
| Entity control plane | Xallet-specific | Own identity, provider account links, grants, approvals, routing, audit, sync, and Pocket intent |

The analogy is useful, but Xallet is not simply a Kubernetes replacement. It
coordinates the layers above and below the Load runtime around an entity.

```text
Entity intent and policy
        ↓
Pocket and Items
        ↓
Xallet control plane
        ↓
Node placement and capability routing
        ↓
Live Loads
        ↓
Manager / layer / virtualizer / container provider
        ↓
Provider account session and authorized action
```

## Runtime kinds and managers

Xallet separates runtime objects from the managers and plugins that operate
them. The runtime inventory kinds are:

- **Layer:** a live execution boundary, such as a host process.
- **Manager:** an app, installer, or engine that creates, supervises, or
  provides layers.
- **Virtualizer:** a VM or cloud execution environment.
- **Container:** an isolated container runtime.

Packages are installed artifacts associated with a Manager; they are not a
peer runtime kind to virtualizers or containers. Plugins are replaceable
provider components that implement operations for one or more runtime kinds;
they are not an additional runtime kind.

Examples include:

- Virtualizers: Apple Virtualization, local VM providers, cloud instances
- Container engines: Docker, Podman, Apple Containers
- Managers: Homebrew, Chocolatey, npm, Docker Desktop, Podman, and browser apps
- Layers: browser adapters, Telegram, WhatsApp, scripts, and local models

### Virtualizer adapters

A virtualizer adapter is the Xallet integration for a system that creates and
controls an isolated machine environment. It translates Xallet Item intent
into the API or CLI of a specific virtualizer, reports inventory and health, and
returns a stable runtime identity. The adapter is not the virtualizer itself
and does not own entity policy.

```text
Xallet Item intent
        ↓
Virtualizer adapter
        ↓
Apple Virtualization / local VM provider / cloud instance API
        ↓
Guest runtime running the Load
```

The same interface can later support multiple virtualizers without changing
entity routing, grants, Pocket identity, or audit behavior.

The first cloud virtualizer components are intentionally small standalone
provider components:

- `cloudflare`: deploy/remove a Worker through Wrangler or a manifest-provided
  project command;
- `vercel`: deploy/remove a project through the Vercel CLI or a manifest-provided
  project command; and
- `generic`: execute an explicitly declared deploy/remove command for another
  provider.

Provider credentials remain in the host environment or declared secret
bindings. The component only normalizes provider commands; Xallet retains
desired state, approvals, Load identity, and audit responsibility.

### Separate provider plugins

Cloud providers run as separately installed plugins instead of being linked
into `xalletd`. The plugin boundary is a versioned JSON Lines request over
stdin/stdout (`xallet.plugin.v1`) with handshake, capability negotiation, and
provider lifecycle operations:

```text
xalletd: Pocket intent, Load identity, provider operation
        ↓  xallet.plugin.v1 handshake + request
xallet-plugin-cloudflare / xallet-plugin-vercel
        ↓  provider CLI or API, using inherited credentials
provider deployment
        ↑  normalized result and provider output
```

The plugin owns provider mechanics; `xalletd` still owns Pocket and Load
state, authorization, retries, and audit. The Pocket Item selects a plugin by
registry source and version. The registry resolves the manifest, selects the
host artifact, verifies its checksum, and installs it into the host plugin
cache before xalletd launches it. If the selected plugin is unavailable, the
Load is reported as unsupported unless the Pocket explicitly supplies a
generic deploy-command. Provider defaults are never embedded in `xalletd`.

### Manager, package, and layer state

Managers, packages, and layers are related but distinct. A Manager is the app,
installer, or engine that operates runtime state. A package or installed
application is an artifact owned or observed through a Manager. A Layer is the
live execution of that artifact on a host. Xallet should track all three in
host inventory:

```text
Manager inventory: app, installer, or engine and its capabilities
Package inventory: installed or available artifacts and provenance
Layer inventory: running instances, health, resource use, and exits
```

The inventory should record at least:

- manager identity, subtype, capabilities, and ownership;
- package or application identity and version;
- installation source and manager provenance (npm, Go, Python, Homebrew,
  system, or another manager);
- host/node and optional virtualizer or container runtime;
- desired state (`installed`, `enabled`, `disabled`, or `removed`);
- observed state (`installed`, `idle`, `starting`, `running`, `stopped`, or
  `failed`);
- live instance count and the desired instance count;
- process IDs or runtime IDs, health, start time, exit reason, and resource
  observations when available.

This lets future package managers report an active installed application
running on a host computer while keeping the Item definition separate from
each live Load and its process observations.

Xallet should expose one Load lifecycle regardless of the substrate:

```text
resolve intent
→ select eligible node
→ select compatible runner
→ resolve managers, packages, applications, and storage
→ materialize Load
→ expose capabilities
→ monitor health
→ restart, retry, migrate, or quarantine
```

For package Items, verification is always observable and installation is an
explicit approved task. The host package adapter translates that approved task
to the local package manager (Homebrew, apt/dnf/pacman, or winget) without
passing package names through a shell. A package Load reports `installed` or
`unsupported`; it is not treated as a long-running process.

Registry manifests describe Item requirements and runner targets. Runtime
code should prefer manifest runner keys and capability requirements over
hard-coded provider hostnames or infrastructure assumptions.

## Entity model

The managed object is an entity digital estate, not a server inventory:

```text
Entity
├── identities and profiles
├── provider accounts
├── device and cloud nodes
├── browser and mobile links
├── account sessions and bindings
├── capabilities, Pockets, Items, and Loads
├── grants and approvals
├── routes and delivery state
└── sync cursors and audit history
```

Every runtime decision should answer:

1. Which entity owns this Pocket, account, or action?
2. Which node and runner can execute it?
3. Which provider session or account binding is used?
4. Which capability and grant authorize it?
5. What happens if the target is unavailable or state has drifted?
6. What audit record explains the resulting change or action?

## Design rules

- Keep entity identity, account links, grants, approvals, routing, and audit in
  Xallet-owned control-plane modules.
- Keep manager, layer, virtualizer, container, package, application, and cloud
  implementations behind replaceable runtime adapters.
- Treat local execution as the default for private sessions, browser context,
  files, and local models; use remote execution for durable APIs, webhooks, and
  always-on integrations.
- Make placement, capabilities, trust, and role explicit on every node.
- Model Pocket and Item intent declaratively, but preserve explicit actions for repair,
  pairing, migration, and other operational workflows.
- Make health, retry, quarantine, approval, and audit first-class runtime
  behavior rather than incidental logging.
- Do not reintroduce old infrastructure services unless they become explicit
  registry Items with a clear entity-facing purpose.

## Product definition

> Xallet is an entity-centered orchestration platform that combines desired
> state, runtime configuration, continuous reconciliation, Pocket and Load
> orchestration, and permissioned digital action execution across local and
> remote environments.
