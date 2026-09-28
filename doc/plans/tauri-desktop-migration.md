# Tauri Desktop Migration

## Boundary

The desktop UI is a Tauri 2 application:

- React/Vite renders the console.
- Rust owns the native window, Tauri commands, native client integrations,
  and connection status for the independently installed local backend.
- `xalletd` remains the Go device/remote host runtime and exposes durable node,
  routing, workload, and sync behavior through its loopback HTTP API. There is
  one local runtime per OS user; the desktop window and menu bar are Link
  clients of that runtime.

This keeps the desktop application independent of Go UI bindings without
forcing the runtime daemon to be rewritten at the same time.

## Development

```sh
npm install
npm --workspace @xallet/desktop-application run dev
```

Tauri requires a stable Rust toolchain. Build and start the backend separately
before starting the desktop. `npm run build:backend` builds its daemon, CLI,
and Package drivers from the repository root; the backend's `xallet service`
commands render, prepare, and register the per-user service definition.
See [Runtime Installation](../xallet-runtime-installation.md).

The Rust client checks the local runtime identity at `/healthz`. If the
backend is unavailable, it displays independent installation/startup guidance;
if another service occupies the endpoint, it reports that conflict. It never
builds or spawns `xalletd`, registers a service, or falls back to `go run`.
It does not honor an `XALLET_DAEMON` executable override. Backend service
configuration uses backend installation paths, not desktop resources.

The menu bar belongs to the desktop client and only opens the UI or reports
runtime status. Closing or uninstalling the client does not change the OS
service or backend state. The desktop's old host/virtualization build flags
and service-uninstall command have been removed; it is always a Link client.

## Packaging

The desktop bundle includes the UI and optional browser-extension artifacts.
It contains no daemon, backend registry, or virtualization entitlement.
Daemon signing and cross-platform builds are owned by `bin/build-daemon.mjs`.
The backend owns the macOS `com.xallet.plist`, Linux `xalletd.service`, and
Windows task definitions through `github.com/xallet/xallet/sdk/runtimeinstall`; the OS owns
process supervision. Native backend lifecycle verification and release
installers remain separate from Tauri packaging.

## Client-owned Nearby transport

The Tauri shell owns Nearby transfer in-process as a Rust desktop link-node
capability. It creates the local listener, temporary credentials, approval
state, inbox, offered files, and byte streams. It uses the local node identity
from `xalletd` only as the capability owner; file bytes and temporary Nearby
credentials never pass through the daemon.

The remaining cross-platform work is packaging and runtime verification of the
Tauri transport on macOS, Windows, and Linux.
