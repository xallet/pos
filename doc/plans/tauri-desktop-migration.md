# Tauri Desktop Migration

## Boundary

The desktop UI is a Tauri 2 application:

- React/Vite renders the console.
- Rust owns the native window, Tauri commands, registry runner execution,
  native integrations, and local runtime discovery/bootstrap.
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

Tauri requires a stable Rust toolchain. Before development or production
frontend builds, `npm run daemon:build` compiles `backend/cmd/xalletd` into the
ignored `app/bin/` directory. The Rust shell starts that deterministic
binary when port 8090 is not already serving a runtime, and writes startup
output to `.xallet/xalletd-desktop.log`. The Rust shell first verifies the
local runtime identity at `/healthz`; it will not start a second daemon when
an incompatible process already occupies the gateway. Set `XALLET_DAEMON` to
use a specific `xalletd` binary or `XALLET_ROOT` to point the shell at a
workspace explicitly. The source-checkout `go run` path is retained only as a
fallback.

The desktop registers a per-user background service when no compatible local
runtime is already present: a `com.xallet.runtime` LaunchAgent on macOS, a
systemd user unit on Linux, or a least-privilege Task Scheduler task on
Windows. Each starts the bundled daemon and keeps it alive independently of
the desktop window. The menu bar is part of the desktop client and only opens
or reports on the runtime; it does not own the daemon.

## Packaging

Release packaging should build `backend/cmd/xalletd` for the same target triple as
the Tauri bundle and place it beside the desktop executable as `xalletd`
(`xalletd.exe` on Windows). The Rust shell first honors `XALLET_DAEMON`, then
looks for that sibling binary, and only uses `go run` in a source checkout.
The bundled daemon is a bootstrap path; it claims the same per-user runtime
lease as a shell-installed daemon and remains available when the desktop
window closes.

## Client-owned Nearby transport

The Tauri shell owns Nearby transfer in-process as a Rust desktop link-node
capability. It creates the local listener, temporary credentials, approval
state, inbox, offered files, and byte streams. It uses the local node identity
from `xalletd` only as the capability owner; file bytes and temporary Nearby
credentials never pass through the daemon.

The remaining cross-platform work is packaging and runtime verification of the
Tauri transport on macOS, Windows, and Linux.
