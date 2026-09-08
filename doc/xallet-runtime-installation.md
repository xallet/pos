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

Set `XALLET_IPC_ROOT` to a short private directory if the data path is too long
for Unix sockets. It defaults to the data root and affects Package sockets and
the private Interface callback only; it does not move state, keys, or the
singleton lease. Each daemon needs its own IPC root. Keep this value stable
across restarts and do not point it at another running daemon's directory.
For service-managed launches, put this setting in the service's environment;
exporting it in an interactive shell does not configure an existing service.
The current desktop-owned service generators do not persist this override.
The headless CLI uses the shared service-configuration SDK to register a macOS
user LaunchAgent, Linux user systemd unit, or Windows user logon task. Migrating
the desktop generators to the same SDK remains release work.

`xallet service render --executable /absolute/path/to/xalletd --root
/absolute/install --data-root /absolute/state --ipc-root /absolute/ipc`
previews a per-user service definition as JSON containing `name` and `content`.
It uses the shared `backend/sdk/runtimeinstall` renderer and works offline.
The renderer supports macOS, Linux, and Windows; `--platform` selects the target
explicitly. It does not register a service or modify an existing installation.
Rendered services explicitly pin platform key custody unless `--key-provider
file` is requested; an inherited service-manager key-provider environment
setting must not silently change that choice.
Use `service prepare` with the same options plus `--directory ABSOLUTE_DIRECTORY`
to publish the definition in an existing directory. It returns `path` and
`created` as JSON, reuses an identical file, and refuses different files or
symlink destinations. It does not invoke the service manager. Do not confuse a
prepared definition with an installed or running service.
On macOS, `service register` accepts the same options and directory, publishes
the definition, and calls `launchctl bootstrap` for the current non-root user's
GUI domain. It does not unload or replace existing services. A failed bootstrap
leaves the definition available for inspection; a successful registration can
start the daemon but does not prove API readiness. Check `xallet status`
afterward. Registration has been exercised with a fake runner, not by changing
the development machine's services.
On Linux, registration first requires `xalletd.service` to be reported as
`not-found` with no fragment path. It then publishes the definition and invokes
`systemctl --user enable --now` without forcing replacement. An existing unit
or an uncertain manager response blocks the operation before file publication.
This is fake-runner tested, not yet native-Linux verified.
The macOS output passes native `plutil` validation; Linux service-manager
execution and native Windows task registration still require verification.
Windows previews require `--user-id` with an explicit account name or SID and
local drive paths. They use an interactive, least-privilege principal and a
direct daemon command rather than a shell wrapper. UNC/device paths, alternate
data streams, and percent-expansion paths are rejected. XML structure follows
the [Task Scheduler schema](https://learn.microsoft.com/en-us/windows/win32/taskschd/task-scheduler-schema).

On Windows, `service register` publishes the task definition, then invokes
Windows PowerShell from the system directory with profiles disabled. The
registration script rejects elevated sessions and requires `--user-id` to
match the current account name or SID. Task Scheduler is called with
create-only semantics: an existing `Xallet Runtime` task is never updated.
The new task runs at user logon, not immediately on registration. A rejected
registration leaves the prepared definition in place. Native Windows execution
and directory ACL protection remain validation work; script tests alone do
not establish installation readiness.
Windows registration passes the rendered XML directly in the encoded command,
not by reopening the prepared file. Oversized definitions fail before file
publication. This binds registration to the requested configuration, not to an
immutable executable: normal installation-directory protection is still needed.

Use `XALLET_DATA_ROOT` when a managed install needs to choose an explicit
per-user runtime directory. Use `XALLET_ROOT` for registry/source files and
`XALLET_STATE_PATH` when durable state must live at a specific path.

The daemon also accepts `--root`, `--data-root`, `--ipc-root`, `--bind`, and
`--node-key-provider` startup options. Flags override the corresponding
environment variables. A selected installation root becomes the default data
root only when no data root is supplied; IPC defaults to the selected data root.
These options carry non-secret settings only. `xalletd --help` exits before
creating state or acquiring the runtime lease. Service managers can use these
arguments directly without a shell wrapper.

The runtime is local-only by default. Its HTTP control surface binds to
`127.0.0.1:8090`; remote nodes use their explicit peer transport and
authentication paths rather than exposing the local desktop gateway.

If the OS credential store cannot provide an existing peer signing key,
`xalletd` still starts its privacy-safe Computer observation surface. It keeps
the same public Computer identity and history, does not generate a replacement
for an owned Entity, and rejects peer-signing operations until the original
protected key is restored.
