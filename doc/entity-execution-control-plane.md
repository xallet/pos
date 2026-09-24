# Xallet Entity Execution Control Plane

## Purpose

Xallet is an entity-centered execution and control plane. It manages the
environment required to run digital capabilities for an entity, from organizers,
managers, execution packages, virtualizers, and containers through live Loads, provider
sessions, permissions, and authorized actions.

An entity may be a person, company, team, household, agent, or organization.
The entity owns the policy, identities, accounts, grants, routes, Pockets,
and audit history. Nodes and runtimes are execution resources that serve the
entity.

## The composed model

Xallet incorporates the useful philosophies of several infrastructure systems,
but applies them to an entity's complete digital environment:

| Package | Reference philosophy | Xallet responsibility |
| --- | --- | --- |
| Desired state | Terraform | Declare the entity, nodes, accounts, Pockets, routes, grants, and target runtime state |
| Configuration and actions | Ansible | Perform explicit setup, pairing, installation, repair, and migration tasks |
| Reconciliation | Puppet | Detect and correct drift in policy, capabilities, sessions, routes, and Load state |
| Runtime orchestration | Kubernetes | Place, start, stop, restart, route, health-check, and recover Loads and their providers |
| Entity control plane | Xallet-specific | Own identity, provider account links, grants, approvals, routing, audit, sync, and Pocket intent |

The analogy is useful, but Xallet is not simply a Kubernetes replacement. It
coordinates the packages above and below the Load runtime around an entity.

```text
Entity intent and policy
        ↓
Pocket and Items
        ↓
Organizer (Terraform / Kubernetes / provider API)
        ↓
Xallet control plane
        ↓
Node placement and capability routing
        ↓
Live Loads
        ↓
Composed Organizer / Manager / Builder / Worker Packages
        ↓
Provider account session and authorized action
```

## Packages, Packs, and Packets

Every observed software unit is a Package with one or more Organizer, Manager,
Builder, and Worker roles. A virtualizer is an Organizer Package;
a browser or installer is a Manager Package; Node.js and Python are Builder
Packages. A Worker Pack is the live instance of a Worker Package.

A Container is not a Package role: it is a Container Pack created by a
Manager Package and may contain Worker Packs. Plugins are replaceable provider
components that implement operations for Packages, Packs, Packets, or virtualizer
Items; they do not alter the Package graph.

An **Organizer** Item is a Pocket-level control-plane action. It plans,
applies, observes, and removes desired state through Terraform, Kubernetes, or
a direct provider API. Loads are realized through Worker or Container Packs
and may also target virtual Computers.

Examples include:

- Virtualizers: Apple Virtualization, local VM providers, cloud instances
- Container engines: Docker, Podman, Apple Containers
- Managers: Homebrew, Chocolatey, npm, Docker Desktop, Podman, and browser apps
- Packages: browser adapters, Telegram, WhatsApp, scripts, and local models

### Virtualizer adapters and organizers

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

Cloud deployment integrations are organizers, not virtualizers. The first
standalone provider organizers are intentionally small:

- `cloudflare`: deploy/remove a Worker through Wrangler or a manifest-provided
  project command;
- `vercel`: deploy/remove a project through the Vercel CLI or a manifest-provided
  project command; and
- `kubernetes`: validate, apply, observe, and remove a Kubernetes manifest
  directory through `kubectl`; and
- `terraform`: initialize, plan, apply, observe, and destroy a Terraform
  working directory so Xallet can use the Terraform provider ecosystem; and
- `generic`: execute an explicitly declared deploy/remove command for another
  provider.

Provider credentials remain in the host environment or declared secret
bindings. The organizer only normalizes provider operations; Xallet retains
Pocket intent, approvals, Load identity, and audit responsibility.

The runner contract is provider-neutral: a service declares `driver:
deploy-command` and names its selected Organizer Package through explicit
`provider` and `component` metadata. The kernel never infers deployment
behavior from provider names such as Cloudflare or Vercel.

### Separate provider plugins

Cloud providers run as separately installed plugins instead of being linked
into `xalletd`. The plugin boundary is a versioned JSON Lines request over
stdin/stdout (`xallet.plugin.v1`) with handshake, capability negotiation, and
provider lifecycle operations:

```text
xalletd: Pocket intent, Load identity, provider operation
        ↓  xallet.plugin.v1 handshake + request
xallet-package-cloudflare / xallet-package-vercel
        ↓  provider CLI or API, using inherited credentials
provider deployment
        ↑  normalized result and provider output
```

The plugin owns provider mechanics; `xalletd` still owns Pocket and Load
state, authorization, retries, and audit. An organizer Item selects a
plugin by registry source and version. The registry resolves the manifest, selects the
host artifact, verifies its checksum, and installs it into the host plugin
cache before xalletd launches it. If the selected organizer is unavailable,
the organizer Item state is reported as unsupported. Provider defaults are
never embedded in `xalletd`.

Organizer changes are safe by default: Xallet runs validate and plan, then
records an `approval-required` organizer state before applying or removing
remote resources. A user approves or rejects the pending action through
`POST /api/pockets/{pocketId}/items/{organizerItemId}/organizer/approve` or `/reject`. An organizer Item can
opt into `approval: automatic` only when unattended reconciliation is intended.
Provider plugins normalize observations into resource, desired, ready, native
ID, and endpoint summaries; raw Terraform and Kubernetes state remains inside
the provider boundary.

### Pocket authoring and API input

A Pocket has one desired-state model and two request representations. The
portable authoring form is a Kubernetes-shaped YAML resource with
`apiVersion: xallet.io/v1alpha1`, `kind: Pocket`, `metadata`, and `spec`; send
it to `POST /api/pockets` or `PUT /api/pockets/{pocketId}` as
`application/yaml`. The desktop console and programmatic clients may continue
to send the existing flat JSON Pocket input as `application/json`. Both forms
normalize into the same Pocket Items, per-organizer-Item state, and live Loads.

The YAML resource does not carry a `$schema` field. The optional schema at
`infra/registry/schemas/xallet-pocket.schema.json` supports editor completion
and CI validation. The canonical examples and field rules are in
[Pockets and Runtime Interfaces](pockets-runtime-interfaces.md#pocket-yaml-resource).

### Manager, package, and package state

Managers, packages, and packages are related but distinct. A Manager is the app,
installer, or engine that operates runtime state. A package or installed
application is an artifact owned or observed through a Manager. A Package is the
live execution of that artifact on a host. Xallet should track all three in
host inventory:

```text
Manager inventory: app, installer, or engine and its capabilities
Package inventory: installed or available artifacts and provenance
Package inventory: running instances, health, resource use, and exits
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

This lets future package managers report installed applications and their
provenance while keeping Computer inventory separate from Pocket Items and
their live Load observations.

Xallet should expose one Load lifecycle regardless of the substrate:

```text
resolve Pocket intent
→ select eligible node
→ reconcile organizer when configured
→ select compatible Item runner
→ materialize Item Load
→ expose capabilities
→ monitor health
→ restart, retry, migrate, or quarantine
```

Organizer provisioning is always observable and approval-gated. A
registry-backed Organizer selects a local manager through its Service runner;
the `xallet.shell` Organizer executes explicitly declared platform commands.
Both paths refresh and verify Computer inventory after the change.

Pocket Items accept `worker`, `container`, `virtualizer`, and `organizer`.
The first three materialize Loads; an Organizer reconciles desired state and
records Organizer state instead. Managers remain Computer-owned inventory and
never become Pocket setup records.
Xallet rejects legacy package, process, and capability Item kinds rather than
silently translating them.

Registry manifests describe Item requirements and runner targets. Runtime
code should prefer manifest runner keys and capability requirements over
hard-coded provider hostnames or infrastructure assumptions.

## Entity model

The managed subject is an entity digital estate, not a server inventory:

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
- Keep manager, package, virtualizer, container, package, application, and cloud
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
