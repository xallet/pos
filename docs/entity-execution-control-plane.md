# Xallet Entity Execution Control Plane

## Purpose

Xallet is an entity-centered execution and control plane. It manages the
environment required to run digital capabilities for an entity, from
virtualizers and containers through packages and live processes, provider sessions,
permissions, and authorized actions.

An entity may be a person, company, team, household, agent, or organization.
The entity owns the policy, identities, accounts, grants, routes, workloads,
and audit history. Nodes and runtimes are execution resources that serve the
entity.

## The layered model

Xallet incorporates the useful philosophies of several infrastructure systems,
but applies them to an entity's complete digital environment:

| Layer | Reference philosophy | Xallet responsibility |
| --- | --- | --- |
| Desired state | Terraform | Declare the entity, nodes, accounts, workloads, routes, grants, and target runtime state |
| Configuration and actions | Ansible | Perform explicit setup, pairing, installation, repair, and migration tasks |
| Reconciliation | Puppet | Detect and correct drift in policy, capabilities, sessions, routes, and workload state |
| Runtime orchestration | Kubernetes | Place, start, stop, restart, route, health-check, and recover workloads and containers |
| Entity control plane | Xallet-specific | Own identity, provider account links, grants, approvals, routing, audit, sync, and workload intent |

The analogy is useful, but Xallet is not simply a Kubernetes replacement. It
coordinates the layers above and below the workload runtime around an entity.

```text
Entity intent and policy
        ↓
Xallet control plane
        ↓
Node placement and capability routing
        ↓
Virtualizer / VM / container engine
        ↓
Package and language runtime
        ↓
Process / adapter / local model / script
        ↓
Provider account session and authorized action
```

## Execution substrates

Virtualizers, container engines, package managers, and live processes are
replaceable execution adapters beneath `xalletd`. Examples include:

- Virtualizers: Apple Virtualization, local VM providers, cloud instances
- Container engines: Docker, Podman, Apple Containers
- Package and language runtimes: npm, Go, Python, Homebrew, system packages
- Live processes: browser adapters, Telegram, WhatsApp, scripts, and local models

### Virtualizer adapters

A virtualizer adapter is the Xallet integration for a system that creates and
controls an isolated machine environment. It translates Xallet workload intent
into the API or CLI of a specific virtualizer, reports inventory and health, and
returns a stable runtime identity. The adapter is not the VM itself and does
not own entity policy.

```text
Xallet workload intent
        ↓
Virtualizer adapter
        ↓
Apple Virtualization / local VM provider / cloud instance API
        ↓
Guest runtime running the workload
```

The same interface can later support multiple virtualizers without changing
entity routing, grants, workload identity, or audit behavior.

### Package and application state

Packages and processes are related but distinct. A package or installed
application is an available artifact; a process is a live execution of that
artifact on a host. Xallet should track both in host inventory:

```text
Package/application inventory: installed or available, currently idle
Live process inventory: running instances, health, resource use, and exits
```

The inventory should record at least:

- package or application identity and version;
- installation source and manager (npm, Go, Python, Homebrew, system, or
  another packager);
- host/node and optional virtualizer or container runtime;
- desired state (`installed`, `enabled`, `disabled`, or `removed`);
- observed state (`installed`, `idle`, `starting`, `running`, `stopped`, or
  `failed`);
- live instance count and the desired instance count;
- process IDs or runtime IDs, health, start time, exit reason, and resource
  observations when available.

This lets future packagers report an active installed application running on a
host computer while keeping the installed artifact separate from each live
process instance.

Xallet should expose one workload lifecycle regardless of the substrate:

```text
resolve intent
→ select eligible node
→ select compatible runner
→ resolve packages, applications, and storage
→ launch workload
→ expose capabilities
→ monitor health
→ restart, retry, migrate, or quarantine
```

Registry manifests describe workload requirements and runner targets. Runtime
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
├── capabilities and workloads
├── grants and approvals
├── routes and delivery state
└── sync cursors and audit history
```

Every runtime decision should answer:

1. Which entity owns this workload, account, or action?
2. Which node and runner can execute it?
3. Which provider session or account binding is used?
4. Which capability and grant authorize it?
5. What happens if the target is unavailable or state has drifted?
6. What audit record explains the resulting change or action?

## Design rules

- Keep entity identity, account links, grants, approvals, routing, and audit in
  Xallet-owned control-plane modules.
- Keep virtualizer, container, package, application, and cloud implementations behind
  replaceable runtime adapters.
- Treat local execution as the default for private sessions, browser context,
  files, and local models; use remote execution for durable APIs, webhooks, and
  always-on integrations.
- Make placement, capabilities, trust, and role explicit on every node.
- Model workload state declaratively, but preserve explicit actions for repair,
  pairing, migration, and other operational workflows.
- Make health, retry, quarantine, approval, and audit first-class runtime
  behavior rather than incidental logging.
- Do not reintroduce old infrastructure services unless they become explicit
  registry workloads with a clear entity-facing purpose.

## Product definition

> Xallet is an entity-centered orchestration platform that combines desired
> state, runtime configuration, continuous reconciliation, workload
> orchestration, and permissioned digital action execution across local and
> remote environments.
