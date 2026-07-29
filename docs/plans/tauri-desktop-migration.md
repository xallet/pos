# Tauri Desktop Migration

## Boundary

The desktop UI is a Tauri 2 application:

- React/Vite renders the console.
- Rust owns the native window, Tauri commands, registry runner execution,
  native integrations, and `xalletd` process supervision.
- `xalletd` remains the Go device/remote host runtime and exposes durable node,
  routing, workload, and sync behavior through its loopback HTTP API.

This keeps the desktop application independent of Go UI bindings without
forcing the runtime daemon to be rewritten at the same time.

## Development

```sh
npm install
npm --workspace @xallet/desktop-application run dev
```

Tauri requires a stable Rust toolchain. Before development or production
frontend builds, `npm run daemon:build` compiles `backend/xalletd` into the
ignored `src-tauri/bin/` directory. The Rust shell starts that deterministic
binary when port 8090 is not already serving a runtime, and writes startup
output to `.xallet/xalletd-desktop.log`. Set `XALLET_DAEMON` to use a specific
`xalletd` binary or `XALLET_ROOT` to point the shell at a workspace explicitly.
The source-checkout `go run` path is retained only as a fallback.

## Packaging

Release packaging should build `backend/xalletd` for the same target triple as
the Tauri bundle and place it beside the desktop executable as `xalletd`
(`xalletd.exe` on Windows). The Rust shell first honors `XALLET_DAEMON`, then
looks for that sibling binary, and only uses `go run` in a source checkout.

## Client-owned Nearby transport

The Tauri shell owns Nearby transfer in-process as a Rust desktop link-node
capability. It creates the local listener, temporary credentials, approval
state, inbox, offered files, and byte streams. It uses the local node identity
from `xalletd` only as the capability owner; file bytes and temporary Nearby
credentials never pass through the daemon.

The obsolete Wails bridge no longer contains a Nearby implementation. The
remaining cross-platform work is packaging and runtime verification of the
Tauri transport on macOS, Windows, and Linux.
