# Xallet Runtime Installation

Xallet has one local runtime per OS user and runtime data directory. The
runtime is the durable part of Xallet; the desktop app, CLI, browser links,
and other clients attach to it.

```text
One OS user / one Xallet runtime
├─ xalletd             local policy control plane and Main peer
├─ Host Broker Package native capability enforcement
└─ Link clients        Desktop, menu bar, browser extension, CLI, and mobile links
```

The desktop bundle includes the `xalletd` executable so a new installation can
start immediately. That does not make the desktop window the owner of the
runtime. If a compatible `xalletd` is already running, the desktop attaches to
it. If it starts the bundled daemon as a bootstrap fallback, the daemon stays
available after the desktop window closes.

The Host Broker is not a second control plane. It is a supervised Organizer
Package selected by the runtime composition. `xalletd` decides whether an
action is authorized; the broker enforces the approved native capability
immediately before a Worker Package can act.

Process and filesystem admission resolve the native executable, requested
working directory, or existing filesystem symlinks inside the Host Broker and
place the canonical native values in the short-lived permit. The consuming
Package must use those values, so it cannot silently re-resolve a command
through a changed `PATH`, change its working directory, or traverse a symlink
after approval. Removing a symlink itself is refused. Network-listen admission
also refuses wildcard and hostname-based bind targets; an explicit local
address is required unless a future ingress capability authorizes broader
exposure.

## Runtime ownership

`xalletd` claims a per-user runtime lease before opening the durable control
plane. The lease is held for the process lifetime and publishes a local,
credential-free descriptor at:

```text
<XALLET_DATA_ROOT>/.xallet/runtime.json
<XALLET_DATA_ROOT>/.xallet/runtime.lock
```

The descriptor identifies the local runtime protocol, version, process, bind
address, state path, and (when available) public node ID. It never contains
recovery material, passkeys, bearer tokens, or provider secrets. A second
`xalletd` using the same runtime data root is rejected by the OS file lease.

The desktop also verifies `/healthz` before attaching. It requires the
`xalletd` service identity and the `xallet.runtime/v1` protocol. A random
process or incompatible daemon occupying port 8090 is reported as an occupied
runtime; the desktop does not launch a competing daemon on top of it.

## Installation modes

The same runtime supports two user-facing installation paths:

- **Desktop installation:** installs Xallet Desktop and its bundled runtime.
  On macOS, the desktop registers the bundled runtime as the
  `com.xallet.runtime` per-user LaunchAgent. On Linux it registers a systemd
  user unit at `~/.config/systemd/user/xalletd.service`. On Windows it
  registers a least-privilege Task Scheduler task named `Xallet Runtime`. The
  desktop window and menu
  bar remain Link clients; closing the window does not stop the runtime.
- **Headless installation:** installs `xalletd` through a shell or package
  manager. Xallet Desktop later discovers the running local runtime and joins
  it instead of creating another one.

The macOS menu-bar client is part of Xallet Desktop. It provides `Open Xallet`,
runtime status, and quit actions while the LaunchAgent keeps the control plane
alive. Quitting the menu-bar client does not remove the LaunchAgent or stop
`xalletd`; removal is an explicit installation action.

Use `XALLET_DATA_ROOT` when a managed install needs to choose an explicit
per-user runtime directory. Use `XALLET_ROOT` for registry/source files and
`XALLET_STATE_PATH` when durable state must live at a specific path.

The runtime is local-only by default. Its HTTP control surface binds to
`127.0.0.1:8090`; remote nodes use their explicit peer transport and
authentication paths rather than exposing the local desktop gateway.

If the OS credential store cannot provide an existing peer signing key,
`xalletd` still starts its privacy-safe Computer observation surface. It keeps
the same public Computer identity and history, does not generate a replacement
for an owned Entity, and rejects peer-signing operations until the original
protected key is restored.
