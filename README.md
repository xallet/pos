# Xallet

Xallet is a wallet for digital life: a control and command center for digital
accounts, provider identities, account data, and user-authorized actions.

It gives a person or organization one place to connect social accounts,
financial accounts, browser profiles, and other provider accounts, then route
approved data or actions between those providers and the services that need to
send or receive on the entity's behalf. WhatsApp, Telegram, browser spokes,
local scripts, model runtimes, and cloud webhooks are adapters into that wallet.

## Current Shape

- **Account console:** Tauri + Rust + React app for inspecting connected providers,
  approved routes, adapter services, ports, and logs.
- **Xallet shell:** `backend/xalletd` is the backend node runtime. As a device
  peer it runs inside or beside the desktop app; as a remote peer it runs as the
  cloud/server runtime for durable webhooks, public APIs, routes, and sync.
- **Registry:** `xalletd` resolves provider adapters from a development
  filesystem, packaged bundle, or remote registry; each source exposes the
  same `xallet.registry.bundle.v1` contract.
- **Managed OCI runtime:** `xalletd` directly builds, pulls, creates, starts,
  observes, logs, stops, and removes adapter containers through Docker, Podman,
  or Apple Container. Docker Compose is not part of the runtime path.
- **Entity nodes:** desktop apps, cloud runtimes, Chrome/Firefox/Safari extensions, iOS apps, and
  sync providers join the entity graph with device or remote placement and
  capability-specific behavior.
- **Entity router:** SQLite-backed account links, capability routes, scoped
  grants, approvals, signed node deliveries, retry state, quarantine, and audit.
- **Portable workloads:** `infra/workloads/` contains deployable or local
  action-handler starters that participate in account routes.

The old Proof of Presence backend, migrations, portal, radar, pager, and mirror
services have been removed from the active backend. Those concerns should return
only as explicit provider adapters, account routes, or connectors when they
serve the digital-wallet model.

## Workspace Layout

- `backend/xalletd/`: local runtime daemon entrypoint.
- `backend/internal/runtime/`: registry loading, host/workload state, runtime API, and supervision.
- `backend/internal/display/`: Xallet-owned display protocols, CDP transport,
  semantic controllers, observation, input, capture, and authenticated VNC
  gateway contracts.
- `frontend/apps/desktop-application/`: Tauri/Rust desktop gateway console with a React/Vite frontend.
- `frontend/exts/browser-extension/`: the Xallet browser extension (hub) for browser capabilities and runtimes.
- `frontend/mods/`: independent, stand-alone browser spokes and runtimes shipped separately from the browser extension.
- `src/lib/runtime-core/`: shared manifest, registry source, host capability, and runtime state types.
- `frontend/libs/browser-ext-sdk/`: Hub/spoke messaging SDK.
- `infra/registry/services/`: development filesystem source for service manifests.
- `infra/registry/schemas/`: JSON schema for service manifests.
- `infra/workloads/`: portable workload starters such as Telegram webhook and local script runner.
- `infra/image/telegram/`: local Telegram Bot API container.

## Quick Start

1. Install JS workspace deps: `npm install`.
2. Install the stable Rust toolchain from [rustup.rs](https://rustup.rs/).
3. Start the desktop app: `npm --workspace @xallet/desktop-application run dev`.
4. Build shared runtime types: `npm --workspace @xallet/runtime-core run compile`.
5. Run the Go runtime tests: `cd backend && go test ./internal/runtime ./xalletd`.
6. Use the desktop or another Xallet client to enable the workloads the entity
   needs. The client submits desired state to `xalletd`; it never invokes an
   OCI engine itself. Desired state is persisted and continuously reconciled
   across daemon and engine restarts.

Default local ports:

- WhatsApp REST adapter: `http://localhost:3003`
- Telegram Bot API: `http://localhost:3002`
- Telegram stats: `http://localhost:8082`
- Ollama: `http://localhost:11434`
- xalletd default: `http://localhost:8090`

## Service Registry

The desktop app reads the resolved catalog from `xalletd` at
`GET /api/registry/services`; it does not read development files directly.
`xalletd` defaults to `infra/registry/services/*.xallet.yaml` for development,
but supports these runtime selections:

- `XALLET_REGISTRY_SOURCE=filesystem` with optional `XALLET_REGISTRY_ROOT`.
- `XALLET_REGISTRY_SOURCE=bundle` with `XALLET_REGISTRY_BUNDLE` pointing to a
  packaged JSON/YAML bundle.
- `XALLET_REGISTRY_SOURCE=remote` with `XALLET_REGISTRY_URL` pointing to a
  registry endpoint returning `xallet.registry.bundle.v1`.

Manifest runners are runtime targets:

- `local` maps to the desktop runtime target.
- `web-extension` maps to the browser extension link target.
- cloud/deploy keys such as `cloudflare`, `vercel`, `render`, `fly`, or `aws-lambda` are dynamic host targets, not hardcoded runtime constants.

Prefer the generic `deploy-command` runner for new cloud providers unless a provider-specific driver is genuinely needed.

## Managed OCI Control Plane

`xalletd` behaves like a small, host-scoped container cluster. Clients declare
that a workload or application should be running or stopped. The daemon owns:

- engine discovery and per-service placement;
- image pull/build, container creation, ports, and volumes;
- observed-state inspection, health, logs, and restart backoff;
- convergence from persisted desired state after process or engine failure; and
- cleanup when desired state changes to stopped.

Docker, Podman, and Apple Container are node runtime adapters beneath Xallet.
They are not operator-facing lifecycle tools in the Xallet workflow.
Each OCI workload explicitly pins its engine adapter, and source-built
workloads explicitly name their `Containerfile`. The application definition is
Compose-like, while persisted desired state and reconciliation are
Kubernetes-like.

The next runtime abstraction is a **Pocket**: Xallet's pod-like scheduling and
lifecycle unit. Pocket execution, networking, and storage are separated behind
the proposed XRI, XNI, and XSI boundaries. See
[doc/pockets-runtime-interfaces.md](doc/pockets-runtime-interfaces.md).

Control-plane clients update a load through
`PUT /api/loads/{loadId}/desired` with `{"status":"running"}` or
`{"status":"stopped"}`. The API persists the request, wakes the controller,
and returns `202 Accepted`; convergence is reported through load status.

## Node Model

Xallet nodes use composable roles:

- `host` means the node runs Xallet workloads and route execution capabilities.
- `link` means the node exposes browser, mobile, or provider context.
- `sync` means the node stores and forwards entity control-plane data.
- A node may combine roles, such as a desktop or cloud node with `roles=[host,sync]`.
- `placement=device` means the node lives on a user device, including desktop
  apps, browser extensions, and mobile apps.
- `placement=remote` means the node lives outside the user's device, including
  sync providers, webhook workers, and server runtimes.
- `capabilities` define behavior, such as `core.runtime`,
  `browser.context`, `browser.index`, or `sync.storeForward`.
- Service `features` describe domain behavior built on top of capabilities,
  such as policy indexing or privacy monitoring.

All nodes should belong to an entity graph so device nodes and remote nodes can
discover each other and sync through explicit grants, routes, audit events, and
per-node cursors.

See [doc/node-runtime-architecture.md](doc/node-runtime-architecture.md).
See [doc/entity-routing-kernel.md](doc/entity-routing-kernel.md) for the
working account-to-capability routing flow and control-plane API behavior.
See
[doc/router-current-state-and-content-identity.md](doc/router-current-state-and-content-identity.md)
for the implemented router baseline and CID-addressed identity across
heterogeneous desktop and cloud adapters.
See
[doc/plans/standalone-backend-roadmap.md](doc/plans/standalone-backend-roadmap.md)
for the active plan to make `xalletd` a complete headless operator runtime.
See [doc/managed-oci-runtime.md](doc/managed-oci-runtime.md) for the current
YAML manifest shape, application API, engine operations, and capability
boundaries.
See
[doc/plans/jangolova-display-runtime-transfer.md](doc/plans/jangolova-display-runtime-transfer.md)
for the boundary between Xallet's display runtime and Jangolova's display
interaction engines, including the target-in provider protocol.
See [doc/display-surfaces.md](doc/display-surfaces.md) for display placement
and [doc/plans/display-runtime-expansion.md](doc/plans/display-runtime-expansion.md)
for the X11, Wayland, GPU, media, capture, native, and VM delivery plan. The
tracked implementation checklist is
[doc/plans/display-runtime-backlog.md](doc/plans/display-runtime-backlog.md).

## Link A WhatsApp Account

Run the `whatsapp-account-linker` workload to link a WhatsApp account through
the running `whatsapp-headless` adapter:

```sh
python3 infra/workloads/whatsapp-account-linker/link_whatsapp.py \
  --phone 628912345678 \
  --base-url ${WHATSAPP_HEADLESS_URL:-http://localhost:3003}
```

The workload reaches the Xallet-published host endpoint at `http://localhost:3003`
and prints the one-time pairing code. Its credentials can be supplied with
`WHATSAPP_HEADLESS_USER` and `WHATSAPP_HEADLESS_PASSWORD`.

## Development Notes

- Keep adapters replaceable. Adapter code should capture provider events or
  expose provider actions, then hand normalized requests to Xallet.
- Keep profile/account resolution, permission checks, action routing, and
  persistent account state in Xallet-owned control-plane modules.
- Do not add database-backed backend services unless they are part of a clear registry workload or control-plane feature.
- Do not hardcode provider host names in runtime code; provider targets belong in manifests.
