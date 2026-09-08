# Xallet Executables

Directories under `backend/cmd/` are executable entrypoints. They should own
process startup, configuration, dependency wiring, and transport selection;
durable capability behavior belongs in a scoped component or kernel package.

The main daemon is `backend/cmd/xalletd`. It starts the Xallet kernel and
exposes the control plane. Other `cmd` projects are standalone Package
processes or development tools that connect to Xallet through IPC/RPC.

`backend/cmd/xallet` is the standalone headless client. It communicates only
with xalletd's public `/v1` HTTP interface; it has no database, Package IPC,
or provider implementation dependency. Build it into `dist/` with
`npm run build:cli` or run it in development with `go run ./cmd/xallet --help`.

`backend/cmd/xallet-package-api-v1` is the separately supervised V1 Interface
Package. It receives bounded HTTP messages over Package IPC and calls the
host's named product facade over a private host IPC endpoint. It never owns
the public listener, authentication, CORS, audit, or kernel state.

`backend/cmd/xallet-package-shell-probe` starts the reusable Shell Probe
driver selected by the Shell Organizer Package; it owns declared command
health probes and returns only typed health state.

`backend/cmd/xallet-package-script-runner` starts the Script Worker Package;
approved load-plan scripts and local Worker actions use its Worker boundary.

`backend/cmd/xallet-package-process-runner` starts the persistent Process
Worker Package; long-running native process Loads use its Worker lifecycle
boundary over local Package IPC.

`backend/cmd/xallet-package-host-broker` starts the Host Capability Broker
Organizer Package. It enforces identity-bound `xallet.host.v1` capabilities
after kernel admission and before a Worker Package performs a native action.

`backend/cmd/xallet-package-process-observer` starts the Process Observer
Organizer Package; its native process probe is kept behind the Package
protocol boundary.

`backend/cmd/xallet-package-display-observer` starts the Display Observer
Organizer Package; it reports display readiness without returning desktop
content.

`backend/cmd/xallet-package-computer-observer` starts the Computer Observer
Organizer Package; it reports placement-safe CPU, memory, network, platform,
and container facts without returning host-private details.

`backend/cmd/xallet-package-display-organizer` starts the persistent Display
Organizer Package used for native surface actions over local Package IPC.

`backend/cmd/xallet-package-interaction-engine-organizer` starts the persistent
interaction-engine Organizer Package. Provider tokens remain in its process
environment and provider calls normally use IPC from xalletd.

`backend/cmd/xallet-package-virtualizer-organizer` starts the persistent
Virtualizer Organizer Package. It owns external virtualizer actions, VM disk
mechanics, and local QEMU/Apple Virtualization.framework machine lifecycle
over local Package IPC.

`backend/cmd/xallet-package-webview-organizer` starts the persistent Webview
Organizer Package. It owns CDP and page-scene sessions, DOM actions,
screenshots, and webview events over local Package IPC.

`backend/cmd/xallet-package-filesystem-observer` starts the Filesystem
Observer Organizer Package; host and OCI directory usage probes use its typed
observation boundary.

`backend/cmd/xallet-package-network-observer` starts the Network Observer
Organizer Package; declared HTTP health probes use its typed observation
boundary over persistent local IPC when selected by the registry.

`backend/cmd/xallet-package-drive-mounter` starts the Drive Mounter Organizer
Package; drive-backed disk mounts use its persistent local IPC boundary so the
Package owns rclone/FUSE process mechanics.

`backend/cmd/xallet-package-oci-manager` starts the OCI Manager Package. It
owns Docker, Podman, and Apple Container lifecycle mechanics and typed engine
inventory probes through `xallet.oci.v1`, served over persistent local Package
IPC when selected by the registry.

The provider entrypoints `xallet-package-cloudflare`,
`xallet-package-kubernetes`, `xallet-package-terraform`, and
`xallet-package-vercel` are thin launchers for the scoped Organizer Packages
under `backend/components/organizers/`. They serve persistent local IPC when
selected by the registry, while their provider command mappings do not live in
`cmd`.

## Building Package drivers

From the repository root, `npm run build:packages` builds each unique driver
referenced by the registry manifests into `dist/packages/`, which is the path
used by the registry manifests. A declarative Package does not require a
dedicated executable. Use `--only` for one driver or
`--platform`/`--arch` for a cross-platform build, for example:

```text
node bin/build-packages.mjs --only xallet-package-webview-organizer
node bin/build-packages.mjs --platform windows --arch x64
```

Windows builds append `.exe`; the registry resolves extensionless executable
names to that exact file on Windows before verification and startup. Explicit
extensions are preserved. Use `--output-dir dist/packages-TARGET` when retaining
cross-builds alongside host builds; the default directory holds one target's
drivers, not a multi-platform release bundle.

The build helper only creates Package binaries; it does not start or manage
their runtime lifecycle.

Registry manifests select persistent local IPC for Package processes. IPC
entrypoints pass the transport request context into Package handlers so
kernel-owned deadlines and shutdown cancellation reach native probes and
actions. The stdio path remains available only for direct development
invocation when no `XALLET_PACKAGE_IPC_ENDPOINT` is supplied.
