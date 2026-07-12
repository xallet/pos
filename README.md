# Xallet

Xallet is a wallet for digital life: a control and command center for digital
accounts, provider identities, account data, and user-authorized actions.

It gives a person or organization one place to connect social accounts,
financial accounts, browser profiles, and other provider accounts, then route
approved data or actions between those providers and the services that need to
send or receive on the entity's behalf. WhatsApp, Telegram, browser spokes,
local scripts, model runtimes, and cloud webhooks are adapters into that wallet.

## Current Shape

- **Account console:** Wails + React app for inspecting connected providers,
  approved routes, adapter services, ports, and logs.
- **Xallet shell:** `backend/xalletd` is the backend node runtime. On a device
  host it runs inside or beside the desktop app; on a remote host it runs as the
  cloud/server runtime for durable webhooks, public APIs, routes, and sync.
- **Registry:** `registry/services/*.xallet.json` declares provider adapters,
  capabilities, ports, secrets, health checks, and runner targets.
- **Local adapter stack:** `docker-compose.yml` runs only the adapter/runtime
  services Xallet needs now: WhatsApp, Telegram Bot API, Ollama, and helper
  scripts.
- **Peer nodes:** Chrome/Firefox/Safari extensions and the iOS app connect
  browser/mobile context and constrained capabilities into a host node.
- **Portable workloads:** `workloads/` contains deployable or local
  action-handler starters that participate in account routes.

The old Proof of Presence backend, migrations, portal, radar, pager, and mirror
services have been removed from the active backend. Those concerns should return
only as explicit provider adapters, account routes, or connectors when they
serve the digital-wallet model.

## Workspace Layout

- `backend/xalletd/`: local runtime daemon entrypoint.
- `backend/internal/runtime/`: registry loading, host/workload state, runtime API, and supervision.
- `frontend/apps/desktop-application/`: Wails desktop gateway console.
- `frontend/exts/web-browser-extensions/`: Xallet Hub and browser/runtime spokes.
- `frontend/libs/runtime-core/`: shared manifest, registry, host capability, and runtime state types.
- `frontend/libs/browser-ext-sdk/`: Hub/spoke messaging SDK.
- `registry/services/`: local service manifests loaded by the desktop/runtime hosts.
- `registry/schemas/`: JSON schema for service manifests.
- `workloads/`: portable workload starters such as Telegram webhook and local script runner.
- `infra/docker/telegram/`: local Telegram Bot API container.

## Quick Start

1. Install JS workspace deps: `npm install`.
2. Start the desktop app: `npm --workspace @xallet/desktop-application run dev`.
3. Build shared runtime types: `npm --workspace @xallet/runtime-core run compile`.
4. Run the Go runtime tests: `cd backend && go test ./internal/runtime ./xalletd`.
5. Start local adapter services as needed:
   - WhatsApp: `docker compose up -d whatsapp-bot`
   - Telegram: `docker compose up -d telegram-bot`
   - Ollama: `docker compose up -d ollama`

Default local ports:

- WhatsApp REST adapter: `http://localhost:3003`
- Telegram Bot API: `http://localhost:3002`
- Telegram stats: `http://localhost:8082`
- Ollama: `http://localhost:11434`
- xalletd default: `http://localhost:8090`

## Service Registry

Dynamic service discovery reads `registry/services/*.xallet.json`.

Manifest runners are host targets:

- `local` maps to the desktop host.
- `web-extension` maps to the browser extension peer target.
- cloud/deploy keys such as `cloudflare`, `vercel`, `render`, `fly`, or `aws-lambda` are dynamic host targets, not hardcoded runtime constants.

Prefer the generic `deploy-command` runner for new cloud providers unless a provider-specific driver is genuinely needed.

## Node Model

Xallet has two node roles:

- **Host nodes** run `xalletd`. Device hosts are macOS, Windows, and Linux
  desktop apps. Remote hosts are cloud/server runtimes.
- **Peer nodes** connect to a host and expose constrained capabilities. Current
  peers are Chrome/Firefox/Safari extensions and the iOS app.

All nodes should belong to an entity graph so a device host and remote host can
run at the same time, discover each other, and sync through explicit grants,
routes, audit events, and per-node cursors.

See [docs/node-runtime-architecture.md](docs/node-runtime-architecture.md).

## Request A WhatsApp Pairing Code

Use the GoWA REST API to login a WhatsApp number with a pairing code:

```sh
python infra/scripts/gowa_pair_code.py --phone 628912345678 --base-url ${WHATSAPP_BOT_BASE_URL:-http://localhost:3003}
```

Or via Docker/Make:

```sh
make gowa-pair-code PHONE=628912345678
```

Inside Compose, the helper uses `http://whatsapp-bot:3000`; from the host, use `http://localhost:3003`.

## Development Notes

- Keep adapters replaceable. Adapter code should capture provider events or
  expose provider actions, then hand normalized requests to Xallet.
- Keep profile/account resolution, permission checks, action routing, and
  persistent account state in Xallet-owned control-plane modules.
- Do not add database-backed backend services unless they are part of a clear registry workload or control-plane feature.
- Do not hardcode provider host names in runtime code; provider targets belong in manifests.
