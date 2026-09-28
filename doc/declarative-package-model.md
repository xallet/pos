# Declarative Package Composition

Xallet separates what software is from the process that knows how to operate
it. A registry manifest is a Package definition. It describes identity, role,
capabilities, relationships, platform constraints, and the configuration that
the Package driver needs. It is not required to have a unique Go project or a
unique executable.

```text
Package definition (registry YAML)
        │ selected by a RuntimeComposition
        ▼
Package driver (reusable external process)
        │ versioned xallet.plugin.v1 IPC/RPC
        ▼
Xallet Kernel control plane (run by xalletd)
```

## Package definitions and drivers

`id` identifies the Package that appears in the Computer graph. `driver`
identifies the reusable implementation. `config` is driver-specific,
declarative JSON-shaped data owned by the Package definition. `executable`
names the installed artifact that runs that driver. Several Package
definitions can therefore share one executable while remaining distinct in
the graph and in capability resolution.

The kernel validates only the shared config envelope: it must be an object and
it must be paired with a driver. The selected driver strictly decodes its own
typed config and rejects unknown fields. This lets a future driver introduce
new configuration without making the kernel understand that driver's private
settings.

For example, these definitions describe two different Builder Packages with
one implementation:

```yaml
id: xallet.io/node-builder
name: Xallet Node Builder
version: 0.1.0
protocol: xallet.plugin.v1
roles: [builder]
kinds: [package]
capabilities: [observe, health]
driver: xallet.io/toolchain-observer
config:
  candidates:
    - id: node
      name: Node.js
      kind: interpreter
      commands: [node]
      versionArgs: [--version]
      capabilities: [runtime.node]
  provides: [builder.observe.node]
transport: ipc
executable: dist/packages/xallet-package-toolchain-observer
```

An npm Manager uses the same pattern with a smaller configuration:

```yaml
id: xallet.io/npm-manager
roles: [manager]
kinds: [manager]
capabilities: [apply, remove, observe, health]
driver: xallet.io/installer-manager
config:
  manager: npm
transport: ipc
executable: dist/packages/xallet-package-installer-manager
```

A host software observer follows the same rule. The Package Observer does
not ask the kernel to know what a browser, editor, runtime, or any other
software family is. Its manifest supplies the candidate identities and any
related Package relationships:

```yaml
id: xallet.io/example-package-observer
roles: [organizer]
kinds: [organizer]
provides: [computer.packages]
driver: xallet.io/software-probe
config:
  candidates:
    - packageId: package:manager/example
      name: Example Manager
      kind: application
      sourceKind: application
      roles: [manager]
      capabilities: [example.runtime]
      paths: [example-manager, /opt/example-manager]
      relatedPackages:
        - packageId: package:builder/example-engine
          name: Example Execution Engine
          kind: engine
          sourceKind: runtime
          roles: [builder]
          capabilities: [runtime.example]
      relationships:
        - kind: hosts
          target: package:builder/example-engine
```

The driver only checks the declared paths and emits the declared normalized
records. Adding a candidate, changing its executable paths, or assigning a
different related Package is a registry change; it does not require a new
`xalletd` build.

Software-family awareness is therefore an installed Package choice, not a
kernel feature. If a Package Observer definition is absent from the active
`RuntimeComposition`, xalletd does not scan for that candidate and does not
contain a built-in software catalog. A different Package can provide the same
`computer.packages` observation surface with a completely different candidate
set without changing xalletd. Browser command names, context formats, and Link
capabilities remain inside their own Packages and client edges.

## Declarative service provisioning

Service definitions use the same separation. A service runner declares the
provider-neutral execution shape in `driver`; `implementation` selects the
installed Package that owns the mechanics. The service definition supplies
only intent and non-secret configuration for that Package. It does not create
a new executable or add a provider-specific branch to `xalletd`.

```yaml
id: xallet.host.jangolova
name: Jangolova engine provider
version: 0.1.0
summary: Run the local interaction engine provider.
runners:
  desktop:
    driver: process
    implementation: xallet.io/process-runner
    action: start
    binary: jangolova
    args: [serve-engine-provider]
```

For software that an existing Installer Manager already knows how to install,
use `package-install`. It is a provisioning recipe consumed by the Package
Installer Organizer, not a second executable and not a user-runnable Load:

```yaml
id: xallet.host.jq
name: jq Builder Package
version: 0.1.0
summary: Make jq available to Pocket Items that require it.
capabilities: [runtime.jq]
runners:
  desktop:
    driver: package-install
    implementation: xallet.io/installer-manager
    manager: host
    package: jq
    binary: jq
```

When the native package identifier differs by Computer, declare the portable
Builder capability and let the selected Installer Manager resolve its own
recipe. This is the preferred form for a cross-platform Builder service:

```yaml
id: xallet.host.python
name: Python Builder Package
version: 0.1.0
summary: Make a Python Builder Package available to Pocket Items.
capabilities: [runtime.python]
runners:
  desktop:
    driver: package-install
    implementation: xallet.io/installer-manager
    manager: host
    capability: runtime.python
    binaries: [python3, python]
```

The selected Installer Manager verifies the target first and installs it only
when it is absent. `manager: host` asks that Manager to choose the host's
available native tool; with `capability`, it asks that Manager for a
provider-specific package recipe for the current Computer. A manifest may
name a route such as `homebrew` or `npm` when the package ID is provider-
specific. Use an explicit `package` when the ID is stable, and use
`scripted-load` only when a package cannot be provisioned through an existing
Manager capability.

Builder recipes belong to the selected Installer Manager Package's registry
configuration, rather than to the kernel. For example, the Homebrew Manager
definition can declare:

```yaml
config:
  manager: homebrew
  recipes:
    - capability: runtime.python
      manager: homebrew
      package: python@3.12
      binary: python3
```

The same `xallet.io/installer-manager` driver is reused by Homebrew, APT,
WinGet, MacPorts, Chocolatey, Scoop, and other Manager Packages; each
definition supplies its own native package identifiers. The Go installer
catalogue is retained only for an unconfigured development handler. A
composed runtime uses the selected Manager Package's registry recipes.

When a Pocket needs preparation that no native Manager can express, it may
declare a shell provisioning Organizer. This is still a declarative Pocket
Item, not an unrestricted shell endpoint:

```yaml
items:
  - id: prepare-python
    kind: organizer
    desiredStatus: running
    provision:
      driver: shell
      package: python
      run:
        darwin:
          shell: bash
          script: ./install-python.sh
      verify:
        builders: [runtime.python]
```

Xallet lowers `provision` to the built-in `xallet.shell` Organizer, selects
the current platform variant, fingerprints the exact plan, requests the
Organizer approval, executes it through the Script Worker Package, refreshes
Computer inventory, and requires the declared Builder Package to be observed
afterward. If no suitable Manager or shell recipe is available, the Pocket
remains blocked with an explanation; it does not run a hidden fallback
command.

The same reusable implementations are used by the registry's other
provisioning shapes:

| Service runner shape | Implementation Package | Owns |
| --- | --- | --- |
| `process` | `xallet.io/process-runner` | native Worker process handle |
| `package-install` | `xallet.io/installer-manager` or a scoped Installer Manager | approved installation through an existing package tool |
| `scripted-load` | `xallet.io/script-runner` | approved host provisioning steps |
| `oci` / `devcontainer` | `xallet.io/oci-manager` | Container and engine lifecycle |
| `virtual-machine` | `xallet.io/virtualizer-organizer` | virtual Computer lifecycle |
| `deploy-command` | a selected Organizer, such as `xallet.io/cloudflare` | provider deployment |

`implementationVersion` optionally constrains the compatible Package version.
The `package` field, where present, identifies the Package being installed or
produced; it is not the runner implementation. This keeps a service's product
identity separate from the reusable tool that provisions it.

The registry loader rejects a provisioning runner without an implementation
Package. An explicit RuntimeComposition must select that Package before the
runner can start, stop, or reconcile. A missing or incompatible Package
leaves the Load unavailable and never falls through to a built-in host command.

The same rule applies to outbound event effects. The reusable
`xallet.io/http-delivery` Worker declares the `event.delivery.http` capability
and performs a kernel-prepared, signed HTTP delivery only after an exact
`host.network.connect` permit. Route selection, event filtering, signing,
retry policy, audit, and durable delivery state remain kernel concerns. An
explicit composition without that Worker fails closed rather than allowing
xalletd to make a hidden outbound request.

When no `RuntimeComposition` is configured, xalletd is in its development
composition. In that mode, injected in-memory adapters remain usable for local
development and tests when the referenced Package is not installed. This does
not make the registry field optional, and it does not relax an explicit
composition: installed deployments receive a clear unavailable result when a
declared Package is absent.

At startup, `xalletd` passes the selected Package identity and configuration
to the driver through its process environment for initialization, then uses
the normal versioned Package protocol for requests and responses. The driver
must return the selected Package identity in its handshake. Secret values do
not belong in `config`; use declared secret references and the scoped secret
capability path instead. A persistent Package needing a per-operation value
declares `XALLET_RUNTIME_SECRET_DELIVERY` and uses the one-time private
`xallet.secret-delivery.v1` endpoint/session/opaque-handle flow; the value
never enters the normal Package protocol.

The `xallet.io/peer-route-gateway` Organizer applies the same rule to its
generated local route credential. Its normal `xallet.peer-route.v1` bind
request carries only an opaque handle. For each forwarded request, the
separate `xallet.peer-route-facade.v1` callback carries a body digest and
returns a route-scoped signature plus an exact Host permit; Node private keys,
request bodies, and credential values remain outside both normal Package
messages and declarative configuration.

For active process Workers, the protocol carries two identities when the
runner declares `package`: `packageId` is the reusable implementation Package
that crosses the IPC boundary, while `targetPackageId` is the Package being
run or produced. Authorization and transport admission stay attached to the
implementation; normalized Worker observations use the target so the
Computer graph describes the software the user selected, not the generic
runner that happens to operate it.

## What remains independently built

The build system builds unique driver entrypoints referenced by registry
manifests. It does not build every Package definition as a separate binary.
An independently compiled driver is justified when behavior needs a distinct
process boundary, native dependency, stateful lifecycle, privilege, or
security policy. Its Package definitions can still be declarative and can
still share a public SDK or protocol.

The static Package boundary check verifies that every manifest points to an
existing driver command and that the command imports the scoped component for
that driver. It intentionally allows multiple manifests to point to that
same command.

## Product model

This is an implementation detail behind the product vocabulary:

- every observed software unit is a Package;
- a Package may have Organizer, Manager, Builder, or Worker roles;
- an active Package instance is a Worker;
- a Container is a Manager-created isolation boundary;
- a Pocket declares the desired goal and its Items, while the selected
  Packages and drivers carry out the goal.

The user selects a composition and capabilities. They do not need to know
whether a capability is implemented by one binary, several processes, or a
future remote Package, as long as the Package contract and observed state are
consistent.
