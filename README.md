# Xallet

Xallet helps you use AI with your digital life without giving it your whole
computer.

It is a personal control center that shows what is connected, what is active,
what information an agent can use, and when it needs your permission. Xallet
keeps your accounts, browser context, files, apps, and automations connected to
you—not quietly absorbed into whichever AI tool you try next.

## Library-first software

Xallet is not one application. It is a composable set of Kernel libraries,
protocols, transports, Package SDKs, client SDKs, and extension contracts that
applications and system integrations can embed.

Its distribution goal is straightforward: **application libraries and
composable binaries**. The libraries let an application adopt Xallet behavior;
the binaries let that application—or an operator—run a Node, client, Interface,
or Package without rebuilding the underlying capability.

This repository includes `xalletd` as a reference headless Node distribution
of the Xallet Kernel and `xallet` as its reference command-line client. They
prove and expose the same library contracts available to other distributions;
they do not define the limits of Xallet. The repository does not ship an
official desktop GUI.

The included binaries currently cover the `xalletd` Node runtime, the `xallet`
CLI, Interface processes, Host Packages, and registry-selected Package drivers.
Every binary communicates through the same versioned contracts exposed to
library consumers.

## What it feels like to use

With Xallet, you can:

- install it and immediately inspect a privacy-safe view of the software and
  execution environment on this computer, without creating an account or
  ownership profile;
- connect accounts, other Computers, and external services you choose;
- see what is running or watching on your behalf;
- give an AI helper access to exactly what it needs, for exactly as long as it
  needs it;
- receive a clear request before something touches a private account, browser,
  file, display, or device; and
- keep work on your own computer when it is personal, while using a remote
  computer only when it makes sense.

For example, you could ask an assistant to research something using your own
signed-in browser, save the result to a chosen folder, and send a summary to a
chosen account. Xallet makes each connection visible and asks before the
assistant crosses a boundary you have not already allowed.

## The simple model

Xallet starts in **Observe mode**. It detects this Computer, its Packages,
active Packs, and available Packets. Packets are the Computer's Volumes,
Networks, and Peripherals. Packs are the runtime branch: Worker Packs perform
work and Container Packs provide optional isolation. This is
local and read-only; no Entity or Profile is created.

Packet discovery is composable: selected Filesystem, Network, and Display
Organizer Packages report privacy-safe facts over a versioned contract.
Filesystem paths, network addresses, interface names, and hardware serials do
not enter the Computer graph.

When you want Xallet to control work, connect other peers, or keep permissions,
you establish ownership. Xallet creates a Profile backed by an Entity and a
managing Identity, claims the already-observed Computer without changing its
ID, and enters **Control mode**.

You should only need to think about four things:

| You see | Meaning |
| --- | --- |
| **Profile** | The person, household, team, or persona whose digital life Xallet monitors. |
| **Connections** | Accounts and trusted Computers you choose to connect. |
| **Pockets** | A named setup for a useful outcome, such as “my research browser” or “my personal automations.” |
| **Active now** | Work currently happening for you, with its health, activity, and permission state. |

Everything else—browsers, containers, virtualizers, cloud APIs, packages,
plugins, networks, storage drivers, and runtimes—is how Xallet makes this
work. It is important engineering, but it should stay out of the normal user's
way.

## Our promise

Xallet should always be able to answer:

1. What is connected to me?
2. What is active right now?
3. What can this agent or service access?
4. Why is it allowed, blocked, or asking me?
5. Where is it running, and can I stop it?

If Xallet cannot explain one of those things in plain language, the product is
not finished—regardless of how capable the underlying runtime is.

## Current direction

Xallet runs locally on a computer and can optionally connect trusted peers,
other Computers, accounts, and remote services. Browsers are observed Manager
Packages on a Computer, not Connections. Xallet currently supports monitoring
and managing declared work, provider connections, approvals, display/storage
needs, and safe state across trusted Computers.

`xalletd` is the independently distributed daemon that runs the Xallet Kernel
on the Computer. A CLI, browser link, mobile link, SDK consumer, or another
trusted Computer can connect to it; clients do not carry or start a daemon.

The daemon observes each Computer as one privacy-safe graph. Xallet defines
the Package/Pack/Packet meaning and policy; the embedded CTX library supplies
the generic graph transactions, revisions, cursors, snapshots, and change
streams:

```text
Computer
├── Packages         # installed/available software
└── Packets
    ├── Volumes
    ├── Networks
    └── Peripherals

Pocket
└── Load             # active execution of the Pocket's intent
    └── Packs        # Worker Packs and optional Container Packs
```

A Manager Package creates a Container Pack only when a Load needs isolation.
A Worker Pack may run directly on the Computer, inside a virtual Computer, or
inside a Container Pack.

This graph is available in observe mode before an Entity is established.
Entity ownership adds control, permissions, Pockets, and trusted peer
coordination; it does not change what the Computer observes.

## For developers

The user-facing language deliberately hides the runtime model:

| Product language | Internal model |
| --- | --- |
| Profile | Profile backed by an Entity and managed by Identities |
| Connection | Account link, device link, or node capability |
| Pocket | Portable intent and its Items |
| Active now | Load |
| Permission | Grant or approval |

`xalletd` is the repository's standalone reference runtime and HTTP control
plane. `xallet` is its thin reference client. Independently built services,
agents, extensions, and GUIs may instead compose the SDKs or attach through the
public contracts.

```sh
cd pkg/backend
XALLET_ROOT=../.. XALLET_DATA_ROOT=../.. go run ./cmd/xalletd

# Use the headless client in a second terminal.
go run ./cmd/xallet status
go run ./cmd/xallet computers list
go run ./cmd/xallet packages list

# Optional: establish ownership when control features are needed.
go run ./cmd/xallet entity create
```

`xallet` is a thin client of the public `/v1` interface: it never opens
Xallet's database or invokes a Package directly. Its output is JSON, so it is
safe to use interactively or in automation. When `entity create` generates a
new recovery phrase, save it offline immediately; it is returned once only.
Use `XALLET_URL` to target another trusted daemon and `XALLET_TOKEN` (or
`XALLET_ADMIN_TOKEN`) for a protected non-loopback daemon. Build a distributable
CLI at `dist/<os>-<arch>/xallet` with `npm run build:cli`.

Build the independent backend with `npm run build:backend`, or just the daemon
with `npm run build:daemon`. The daemon and CLI are placed in
`dist/<os>-<arch>/`; reusable Package drivers are placed in `dist/packages/`.
The backend's `xallet service install|upgrade|status|start|stop|uninstall`
commands own the installed daemon, registry, Package drivers, and OS service:
macOS `com.xallet.plist`, Linux `xalletd.service`, and the Windows `Xallet
Runtime` task definition. `service cleanup-legacy` is the explicit cleanup
path for the old development registration. Building does not register or start
a service. See [runtime installation](doc/xallet-runtime-installation.md) for
the stable layout, explicit paths, and registration constraints.

Go packages use the public module identity `github.com/xallet/xallet` even
though their monorepo source lives under `pkg/backend/`. Run
`npm run export:go-module` to stage the module at `dist/go-module/` before
publishing a Go release. See [Go module publication](doc/go-module-publication.md).

The backend is composable. By default, a development daemon activates all
discovered provider Packages. Set `XALLET_COMPOSITION` to a YAML or JSON
`RuntimeComposition` file to select the Packages and capabilities active for a
specific Computer. Inspect the resolved composition at
`GET /v1/composition`.

Development profiles live under `infra/registry/compositions/`: `minimal`,
`desktop`, `guest`, `server`, and `development`. For example:

```sh
XALLET_ROOT=../.. XALLET_COMPOSITION=../../infra/registry/compositions/minimal.xallet.yaml \
  go run ./cmd/xalletd
```

Useful references:

- [Xallet API v1](doc/http-api-v1.md)
- [Pockets and Runtime Interfaces](doc/pockets-runtime-interfaces.md)
- [Software Package Model](doc/software-package-model.md)
- [Computer Runtime Model](doc/computer-runtime-model.md)
- [Entity Routing Kernel](doc/entity-routing-kernel.md)
- [Node Runtime Architecture](doc/node-runtime-architecture.md)
- [Runtime Installation](doc/xallet-runtime-installation.md)
- [Database Migrations](doc/database-migrations.md)
- [Display Surfaces](doc/display-surfaces.md)
- [CTX Runtime Substrate Decision](doc/adr/0002-ctx-runtime-substrate.md)

## Development

```sh
npm install
npm run build
npm --workspace @xallet/runtime run compile
cd pkg/backend && go test ./internal/runtime ./cmd/xalletd
```
