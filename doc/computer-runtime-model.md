# Computer Runtime Model

Status: target architecture. This document defines the vocabulary and ownership
model that future runtime changes must follow. It intentionally does not add a
second public API or claim that every part of the current implementation has
already been migrated.

## Purpose

A **Computer** is a host environment observed by Xallet: a Mac, Windows PC,
Linux server, or a guest environment created by a virtualizer. `xalletd` runs
on a Computer. It is therefore the local control plane for that Computer, not
an external service which merely points at one.

The model is deliberately small:

```text
Computer
  ├─ Xallet Runtime
  │   └─ Organizers
  ├─ Managers
  ├─ Layers
  └─ Containers
```

An Organizer selects and invokes a Manager when the work needs an installed
application. Runtime engines expose execution Layers directly; an OCI runtime
Layer can create Containers through its named engine adapter.

```text
Organizer → Manager → Layer
OCI runtime Layer ──creates──> Container
```

This is an operational relationship, not an assertion that an Organizer owns
the Computer or that a Container is a kind of Layer.

## Terms

### Computer

A Computer is the privacy-safe observed execution environment owned by a host
node. It has no separate entity identity: its owner is the host node. It
contains platform, architecture, CPU, display, redacted network shape, and the
runtime facilities that are currently usable.

A virtualizer can create a guest Computer. That guest is a distinct execution
environment, with its own Managers, Layers, and potentially Containers.

The parent Computer records only the guest's Xallet-owned identifier,
Virtualizer Manager, lifecycle state, and (once explicitly bound) its trusted
guest host-node ID. The guest's own `xalletd` publishes its Managers and
Layers. This preserves the boundary: the parent never infers a guest address,
copies a guest disk path, or treats a VM process as an OCI engine.

### Manager

A Manager is an installed application or control surface that Xallet can
observe and, when approved, invoke on a Computer. It is the *means* by which a
capability is supplied or controlled.

Manager types include:

- **installer** — Homebrew, Apt, Winget, Nix; installs or updates software;
- **browser** — Chrome, Firefox, Safari; supplies browser capability and, when
  paired, a live browser context;
- **virtualizer** — OrbStack, WSL, Docker Desktop's virtual-machine facility;
  supplies virtualized execution environments.
- **OCI runtime** — Podman, Docker Engine/Desktop, containerd, Apple Container;
  creates Containers and provides an OCI execution Layer.

An OCI engine is therefore a Manager application/control surface; the
`oci.containers` Layer is the reusable capability it provides. Likewise sh,
bash, zsh, PowerShell, and Windows `cmd.exe` are not Managers: they are shell
execution variants used by the `xallet.shell` Organizer.

The type describes the Manager's role, not who installed it. For example,
Homebrew may install Chrome, but Chrome remains a Browser Manager and Homebrew
remains an Installer Manager.

### Layer

A Layer is a reusable, versioned execution foundation that is available on a
Computer. It is a capability, not a program instance and not the installer
which supplied it.

Examples:

- `runtime.python@3.12`, `runtime.php@8.4`, and `runtime.node@22`;
- `build.go@1.24` or a compiler/toolchain capability;
- `virtualization.linux`; and
- `oci.containers`.

A Layer records which Manager supplied or verified it when known. OCI Layers
instead record the runtime that implements them. The same Layer may be
supplied by different Managers on different Computers: Python can come from
Homebrew, Apt, Nix, or the operating system.

Xallet Layers are not OCI image filesystem layers. Documentation and APIs must
refer to the latter as **image layers**.

### Container

A Container is a concrete isolated application environment created from an OCI
image. It has processes, configuration, mounts, networks, and a lifecycle. It
consumes the `oci.containers` Layer. It is not itself a Layer.

Only an OCI runtime Manager creates Containers through its engine adapter. A
virtualizer can provide the guest environment in which that Manager/Layer
operates, but does not by itself create application Containers.

```text
Docker Desktop Virtualizer Manager
  └─ supplies virtualization.linux
Docker OCI runtime Manager
  └─ provides oci.containers Layer ─creates→ Telegram Container
```

On native Linux, Podman can supply `oci.containers` directly, without a
virtualizer.

For a guest, the path is deliberately explicit:

```text
parent Computer
  └─ Virtualizer Manager ─creates-computer, controls-computer→ guest Computer
       └─ trusted guest xalletd host node
            └─ guest OCI runtime Layer ─creates→ guest Container
```

The guest binding is an API action, not a guessed network relationship:

- `POST /api/nodes/{parentNodeId}/computer/guests/{guestComputerId}/bind`
  binds `{ "hostNodeId": "..." }` after the guest host is trusted; and
- `GET /api/nodes/{parentNodeId}/computer/guests/{guestComputerId}/oci/{engine}`
  explains the guest OCI resolution without starting a container.

An OCI load can then explicitly select that guest at placement time:

- `PUT /api/loads/{loadId}/placement` with
  `{ "guestComputerId": "computer:guest/..." }` resolves only the guest's
  bound, trusted host and its fresh OCI inventory. The stored placement keeps
  both `targetNodeId` and `guestComputerId`.
- Normal desired-state dispatch then sends the signed, approval-gated command
  only to that target host. The guest Computer ID is part of the signed command
  and idempotency identity, so the command is rejected if it does not match the
  current placement.

This controls the `xalletd` running inside the guest; it does not try to reach
the guest OCI daemon through the parent virtualizer process.

The parent ownership is enforced again when Xallet dispatches a guest-targeted
Load: the guest must still be running, bound to the exact trusted executor,
freshly reporting the selected OCI engine, and controlled by the same local
parent Computer. A stopped, rebound, stale, or incompatible guest blocks the
command instead of allowing it to fall through to an unrelated host.

For the full implemented lifecycle, API contract, QEMU handoff, adapter status,
and change checklist, see [Guest Computer Execution](guest-computer-execution.md).

### Guest enrollment

For a running, unbound guest, the parent creates a short-lived bootstrap with:

- `POST /api/nodes/{parentNodeId}/computer/guests/{guestComputerId}/enrollment`

The response contains a one-time host-only pairing token, the parent/guest
identifiers, and claim/inventory URLs. It is a secret handoff, never manifest
or Computer data. Guest IDs must be URL path-escaped because their normal form
contains `/`.

QEMU provisions this automatically through an `fw_cfg`
`opt/xallet/guest-enrollment` file. A Linux guest `xalletd` reads the standard
firmware path when `XALLET_GUEST_ENROLLMENT_FILE` is not explicitly set. At
startup it signs the claim with its new local node key. The parent admits that
exact claim, promotes the resulting host to trusted, binds it to the guest
Computer, accepts the guest's signed privacy-safe inventory, and removes the
parent-side file.

Other hypervisors can provide the same JSON through their normal config-drive
or cloud-init mechanism. This is deliberately separate from the portable
workload manifest and never puts the token in a QEMU command line, environment
record, or load state.

### Organizer

An Organizer is an Xallet control component executing on a Computer. Registry
Services define organizer behaviour; a Pocket requests that behaviour; the
active Organizer runs in the selected Computer's Xallet runtime.

An Organizer coordinates desired state. For example, it can select Homebrew,
ask for approval, install Python, refresh the Computer inventory, and verify
that `runtime.python@3.12` is available. It does not turn into a container and
does not make a Manager part of a Pocket's portable definition.

## Service and Pocket Boundary

These concepts have separate responsibilities:

```text
Registry Service  = reusable definition of what Xallet can do
Pocket Item       = desired use of a Service in one composition
Computer          = local environment where it can happen
Organizer         = local Xallet component that reconciles the request
Manager           = local installed mechanism it invokes
Layer/Container   = resulting available foundation or application instance
```

A Service declares reusable capabilities, approved runners, and
manager/layer requirements. A Pocket Item can use that Service, or it can use
an explicit Organizer command plan when the Pocket itself owns the
provisioning logic. Both paths execute through the selected Computer's Xallet
runtime and Managers.

Pocket-owned commands are deliberate and visible, not hidden package setup:

- each command declares its intended shell and platform variant;
- each Computer-changing command is approval-gated by default;
- execution, output, selected Manager, and verification are audited; and
- the Item still declares the Layer or Container outcome it expects Xallet to
  verify afterward.

A Pocket must never embed a host path, browser profile, secret value, or an
engine-specific private identifier. Platform-specific commands are allowed
only as explicit Organizer intent, comparable to a reviewed CI workflow—not
as an unstructured escape hatch in a general workload Item.

Examples:

```text
Pocket asks for Python
  → Organizer uses an Installer Manager
  → runtime.python@3.12 Layer becomes available

Pocket-owned Python setup
  → `xallet.shell` Organizer runs the Pocket's approved platform command
    using its declared shell variant and, when requested, an Installer Manager
  → runtime.python@3.12 Layer is verified afterward

Pocket asks for a webhook service
  → planner selects a local OCI engine
  → Xallet resolves Computer → OCI runtime Layer → engine adapter
  → the selected Layer creates the service's Container

If that Layer is unavailable, the Pocket Item is `blocked` with
the missing foundation recorded in its derived runtime state. It does not
silently choose a different engine or retry in a loop.

Pocket asks for browser use
  → Browser Manager exposes a paired, approved browser context
  → Xallet uses that context without recording browser-private data
```

The built-in `xallet.shell` Organizer uses this portable shape:

```yaml
- id: prepare-python
  kind: organizer
  source: xallet.shell
  approval: required
  configuration:
    commands:
      - id: install-python
        # Optional. An explicit installed Manager used by this command.
        # The shell remains an Organizer execution variant.
        manager: manager:homebrew
        run:
          darwin:
            shell: zsh
            script: brew install python@3.12
          linux:
            shell: bash
            script: sudo apt-get install -y python3
          windows:
            shell: cmd
            script: winget install Python.Python.3.12
    verify:
      layers:
        - runtime.python>=3.12
```

The first command Organizer implementation verifies Layers. Container outcome
verification remains a later extension of the same explicit Organizer model.
Use `shell: cmd` for a Windows command that must work without PowerShell;
`auto` intentionally remains PowerShell-oriented so it never reinterprets a
PowerShell script as CMD syntax.

## Ownership and Privacy

- A Computer owns its observed Managers, Layers, and Containers.
- Xallet owns organizer decisions, approvals, audit, Pocket intent, and the
  desired/observed state associated with that intent.
- Managers never grant authority by themselves. Existing node trust, grants,
  approvals, and route checks remain authoritative.
- Computer inventory never persists paths, browser profiles, tabs, URLs,
  cookies, tokens, host names, IP addresses, or MAC addresses merely to report
  availability.

## Required Relationships

The Computer graph should express these relationships explicitly:

```text
Manager ──provides──> Layer
Virtualizer Manager ──creates──> guest Computer
OCI runtime Layer ──creates──> Container
Container ──uses────> oci.containers Layer
Organizer ──selects──> Manager
```

This lets Xallet explain why work is unavailable: the Manager is missing, a
Layer is not available, the OCI layer is unhealthy, approval is required, or a
virtualized guest is unavailable.
