# Software Package Model

Status: canonical product and runtime vocabulary.

Xallet observes a Computer and builds a privacy-safe graph of its software and
execution environment. Every observed software unit is a **Package**. A
Package may have one or more roles:

- **Organizer** — coordinates the execution environment: shells, webviews,
  native displays, filesystems, networks, and virtualizers.
- **Manager** — installs, supervises, hosts, or controls software: browsers,
  installers, package managers, and container managers.
- **Builder** — supplies runtimes, interpreters, compilers, or execution
  engines: Node.js, Python, V8, Java, Go, compilers, workflow engines, and
  game engines.
- **Worker** — describes software that can perform user, business,
  automation, service, or background work.

An **Interface** is a Package boundary, not an additional role. It exposes an
external protocol such as HTTP or ACP and communicates with the kernel through
the Package contract. An Interface Package still has one or more of the four
roles above; for example, ACP is a Worker Package because it performs active
agent-session work while exposing the `interface` protocol kind.

```text
Organizer → Manager → Builder → Worker Package → Worker Pack
Manager → Container Pack → Worker Pack
```

The second line is execution topology, not another Computer inventory branch.
The Manager Package creates the optional Container Pack for a Pocket Load. Pack
is the umbrella for active runtime units: a Worker Pack is an active instance
of a Worker Package, while a Container Pack is an isolation boundary.

A **Pack** is the live observation of an active runtime unit. A Worker Pack
records the active work performed by a Worker Package; a Container Pack records
the Manager-created isolation boundary around that work. Packs record safe
runtime state, health, placement, and Packet use; they do not expose process
names, arguments, or host paths. “Worker” remains the Package role; “Pack” is
the running instance or boundary.

A **Container** is an optional isolation boundary. It is created and managed
by a Manager Package, and may contain zero or more Worker Packs. It is itself a
Container Pack, not a Package role. A Worker Pack may also run directly on a
Computer or inside a virtual Computer.

Software is only one branch of a Computer observation. An observed non-software
unit made available to Packages and Packs is a **Packet**. Packets have one
of three kinds:

- **Volume** — durable or temporary storage;
- **Network** — a connectivity boundary; or
- **Peripheral** — a physical or virtual device capability.

A Packet is not a Package and has no Package role. It is also not a generic
replacement for implementation uses of “resource,” such as CPU and memory
limits, HTTP response objects, provider-native objects, or network traffic.
Packages and Packs may have `uses` relationships to Packets, and observer
Packages may have `observes` relationships to Packets, through the same typed
graph.

Organizer Packages report Packets through `xallet.packet.v1`. The initial host
observers provide one privacy-safe system Volume, aggregate Computer Network,
and display Peripheral. Kind-specific summaries expose storage capacity and
availability, aggregate connectivity and interface count, or peripheral class
and count. Stable Packet IDs are owned by Xallet; native paths, addresses,
interface names, serials, device names, and provider identifiers remain inside
the observing Package. Packet observations are durable but replace-on-refresh,
so an omitted Packet cannot survive indefinitely as stale state.

Package relationships use a small canonical vocabulary:

- `provides` — the source Package supplies or publishes the target Package.
- `requires` — the source Package depends on the target Package.
- `hosts` — an execution Package provides the environment for another Package,
  such as a Manager hosting a Builder or a Builder hosting a Worker Package.
- `creates` — a Package creates a managed Pack or virtual Computer; a Manager
  creates a Container Pack.
- `contains` — a Container Pack contains a Worker Pack.
- `observes` — a trusted Package reports an observation about the target.
- `uses` — a Package or Pack consumes a Packet or another known graph object
  without owning its lifecycle.

Relationship targets are graph identities. Capability and role requirements
that do not name one graph object remain structured Package requirements.

## Host discovery

Xallet observes direct host work at two privacy levels. Arbitrary operating
system processes contribute only aggregate health and count telemetry. A
process that Xallet itself starts and supervises is represented as a Pack,
because its Pocket Load and registry Package identity are already known. The
Pack record still excludes its PID, command, arguments, and executable path.

`xalletd` is itself observed as an Organizer, Manager, and active Pack of a Worker
Package. Its Organizer role coordinates discovered Manager Packages; its
Manager role supervises direct Packs. This makes the local control plane part
of the same graph instead of treating it as invisible infrastructure.

For OCI execution, the container manager is a Manager Package, the Container
is its isolation boundary, and active software inside it is a Pack. A
Xallet-managed Container resolves its Worker Package from the Pocket Load and
registry service identity. An external Container remains an anonymized,
image-backed Pack observation and never gains lifecycle authority.

Virtualizer Packages publish provider-specific capabilities in addition to the
portable guest lifecycle contract. Examples include native display support,
VNC surfaces, snapshots, Linux guests, mounted storage, or OCI integration.
Version probes are bounded and omit raw command failures and local paths.

Installed applications may expose more than one Package when the boundary is
observable without inspecting private process data. For example, a browser is
a Manager Package and its bundled Chromium/V8, Gecko/SpiderMonkey, or
WebKit/JavaScriptCore engine is a Builder Package. A `hosts` relationship joins
the two. Package-manager installation records may also `provide` an observed
browser Manager or toolchain Builder when both observations independently
agree.

Builder observation providers are composable. The generic toolchain observer
accepts explicitly configured candidates, while specialized Builder Packages
own
scoped capabilities such as `builder.observe.python`, `builder.observe.node`,
`builder.observe.go`, `builder.observe.rust`, and `builder.observe.java`.
`builder.observe.php`, `builder.observe.bun`, `builder.observe.deno`,
`builder.observe.perl`, `builder.observe.ruby`, `builder.observe.lua`,
`builder.observe.dotnet`, and `builder.observe.kotlin`.
`builder.observe.gcc`, `builder.observe.clang`, `builder.observe.swift`, and
`builder.observe.zig`.
xalletd invokes all selected observation providers and merges their normalized
facts; each fact retains the Builder Package ID that observed it. Family default
candidate sets remain available only to the unconfigured xalletd development
fallback and are not bundled into the generic Package.

**Events** record what a Pack or its environment did. **Capabilities** record
what a Package or Pack can safely access or perform. Neither changes the
Package, Pack, or Container relationship.

## Pockets

A Pocket is desired execution intent for an Entity, comparable to a
Kubernetes Deployment in that it continuously manages a desired goal. A Pocket
may declare Core Items (network, storage, display) and edge Items. An edge
Item may represent Pack work, a Container, a virtualizer, or an Organizer.
The reconciler resolves those intents against the Package graph and creates
durable Loads for active work.

The public inventory shape is:

```text
Computer
  ├─ Packages
  │   ├─ roles: Organizer, Manager, Builder, Worker
  │   └─ installation observations
  ├─ Packs (live instances of Worker Packages)
  ├─ Packets
  │   ├─ Volumes
  │   ├─ Networks
  │   └─ Peripherals
  └─ typed relationships
```

This vocabulary is canonical across the backend, `/v1`, shared client types,
plugins, optional clients, and documentation. The retired generic runtime term
is not part of Xallet's software vocabulary.
