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

The backend distribution owns `xalletd`, its installation layout, and the OS
service definition. The OS service manager supervises the process. Desktop,
CLI, browser, mobile, and SDK clients connect to the independently installed
backend; they do not bundle the daemon, generate its service configuration,
or start a private fallback process. Closing or uninstalling a client does
not stop the backend, remove its service, or delete its durable state.

`github.com/xallet/xallet/sdk/runtimeinstall` is the authoritative service-definition renderer
and registrar. The backend's `xallet service` commands expose it without
requiring a GUI or a running daemon. A future client installation prompt may
delegate an explicit action to backend installation tooling; it must not
reintroduce client-owned service generation or lifecycle logic.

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

The desktop checks `/healthz` for connection status. It requires the `xalletd`
service identity and the `xallet.runtime/v1` protocol. An unexpected service
or unsupported protocol on port 8090 is reported as occupied. An unavailable
backend produces independent installation/startup guidance. Neither condition
causes a client to build, install, start, or stop a daemon.

## Backend installation and optional clients

Install the backend independently through backend tooling or a package
manager. Install any desired clients separately, before or after the backend.
The service executable and registry paths must refer to the backend
installation, never to a client's application bundle or build directory.

| OS | Backend-owned definition | Supervisor |
| --- | --- | --- |
| macOS | `com.xallet.plist`, label `com.xallet`, published to the selected per-user LaunchAgents directory | launchd in the current user's GUI domain |
| Linux | `xalletd.service`, registered as a user unit | systemd user manager |
| Windows | `Xallet Runtime.xml`, registered as `Xallet Runtime` | Task Scheduler, least-privilege user logon task |

Definitions are generated from explicit executable, installation, state, and
IPC paths. They are not static files with a developer's paths baked in.

From the repository root, `npm run build:backend` builds the daemon, CLI, and
registry Package drivers independently of every frontend workspace. The
daemon and CLI are written to `dist/<os>-<arch>/`; Package drivers are written
to `dist/packages/`. `npm run build:daemon` builds only the daemon and accepts
the existing cross-platform/signing options in `bin/build-daemon.mjs`.
Virtualization signing belongs to that backend build, not desktop feature
flags or app entitlements. Backend builds do not register or start a service.

These commands produce build artifacts, while the backend installer owns the
copy into a stable installation layout. Install a built backend with:

```sh
xallet service install \
  --artifact-dir /absolute/path/to/dist/darwin-arm64 \
  --registry-dir /absolute/path/to/infra/registry \
  --packages-dir /absolute/path/to/dist/packages
```

The default per-user layout is:

```text
Backend/                         installed daemon, registry, and Package drivers
├─ bin/xalletd                   backend daemon
├─ infra/registry                copied registry manifests
├─ dist/packages                 copied reusable Package drivers
└─ .xallet-install.json          backend-owned installation marker
State/                           durable runtime state (preserved on uninstall)
IPC/                             private Package and Interface IPC roots
```

The install command creates the runtime and service directories when needed,
publishes the backend-owned service definition, and registers it with the
current user's OS supervisor. `service upgrade` requires the installation
marker, stops an active service, replaces only the installed daemon, registry,
and Package driver artifacts, and starts the service again. It preserves the
State and IPC roots. `service status` reports definition, supervisor, and
`xalletd` health independently. `service start` and `service stop` ask the OS
supervisor to act; they never spawn a private daemon. `service uninstall`
unregisters the service and removes the marked Backend directory while
preserving State.

All lifecycle commands accept explicit `--install-root`, `--data-root`,
`--ipc-root`, `--directory`, `--port`, and platform custody options. Upgrade
rejects path drift from the installed backend. Install and upgrade reject
relative source paths and symlinked source artifacts.

The old development macOS registration is handled explicitly. Use
`xallet service cleanup-legacy` to remove only
`~/Library/LaunchAgents/com.xallet.runtime.plist`, or pass
`--replace-legacy` to `service install`, `service upgrade`, or `service
register`. No command silently adopts, unloads, or deletes that legacy
registration.

Desktop builds contain the client and optional browser-extension artifacts
only. Start the backend separately before running the desktop in development.
There is no `XALLET_DAEMON`, desktop daemon build step, or `go run` fallback in
the client. The desktop's former host/virtualization feature flags are removed;
the desktop is always a Link client, and host capabilities come from `xalletd`.

The macOS menu-bar client is part of Xallet Desktop. It provides `Open Xallet`,
runtime status, and quit actions while the OS service keeps the control plane
alive. Quitting the menu-bar client does not remove the service or stop
`xalletd`; removal is an explicit backend installation operation.

Set `XALLET_IPC_ROOT` to a short private directory if the data path is too long
for Unix sockets. It defaults to the data root and affects Package sockets and
the private Interface callback only; it does not move state, keys, or the
singleton lease. Each daemon needs its own IPC root. Keep this value stable
across restarts and do not point it at another running daemon's directory.
For service-managed launches, put this setting in the service's environment;
exporting it in an interactive shell does not configure an existing service.
The backend-owned renderer persists this override for all supported service
definitions. Clients do not configure the service environment.

`xallet service render --executable /absolute/path/to/xalletd --root
/absolute/install --data-root /absolute/state --ipc-root /absolute/ipc`
previews a per-user service definition as JSON containing `name` and `content`.
It uses the shared `github.com/xallet/xallet/sdk/runtimeinstall` renderer and works offline.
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
afterward. Registration is tested with a fake runner, not by changing the
development machine's services. Existing client-installed services are not
automatically renamed, adopted, unloaded, or deleted. An operator must
explicitly remove an obsolete registration before installing its replacement;
client startup never performs that operation. `--replace-legacy` is the
explicit exception for the retired development registration named
`com.xallet.runtime`; it never replaces the current `com.xallet` service.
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
