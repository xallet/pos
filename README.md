# Xallet

Xallet is a gateway console for personal accounts, profiles, data, and user-authorized actions.

It gives a person one control surface to decide which account sessions and profile data exist, which runtimes can access them, and where events or actions should be routed. Bots, browser extensions, local scripts, model runtimes, and cloud webhooks are adapters into that console, not the product boundary.

It is being built first as:

- a **desktop host** that behaves like an app-level OrbStack/Docker Desktop for Xallet workloads and private account sessions;
- a **browser-extension host** that can run WebContainer/NodePod-compatible services, expose browser capabilities, and control desktop runners;
- a **cloud deployment path** for portable webhook and automation workloads that do not require local-only session state.

The existing location-based Proof of Presence app is now treated as one workload hosted by Xallet.

## Product Shape

Xallet acts as a personal control plane:

- **Profiles and accounts:** keep track of the user's app profiles, provider identities, account sessions, and link codes.
- **Adapters:** WhatsApp, Telegram, browser spokes, local scripts, and webhooks capture intent or expose capabilities.
- **Action routing:** incoming events are normalized, resolved against identity/profile context, and forwarded to the right service or runtime.
- **Local and cloud execution:** local runtimes handle private sessions, browser state, files, and device context; cloud runtimes handle durable APIs, webhooks, and always-on integrations.

For example, running the WhatsApp runtime locally means Xallet can keep the WhatsApp session close to the user's machine while routing messages, locations, or commands to another Xallet service.

## Workspace Layout

- `frontend/libs/runtime-core/`: shared workload catalog, host capability types, and runtime state helpers.
- `frontend/apps/desktop-application/`: Wails desktop host with a React/Vite frontend.
- `frontend/exts/web-browser-extensions/xallet-hub/`: browser Hub sidebar and spoke registry.
- `frontend/exts/web-browser-extensions/xallet-web-container-runtime/`: WebContainer workload host.
- `frontend/exts/web-browser-extensions/xallet-spoke-nodepod-runtime/`: NodePod workload host scaffold.
- `frontend/libs/browser-ext-sdk/`: shared Hub/spoke messaging SDK.
- `registry/services/`: local service registry manifests, similar in spirit to extension manifests.
- `registry/schemas/`: JSON schemas for registry entries.
- `workloads/telegram-webhook-bot/`: portable Telegram webhook adapter for Cloudflare Workers and Vercel.
- `backend/compass/`, `backend/pager/`, `backend/mirror/`: current Proof of Presence, account-linking, pager, and adapter-facing services.
- `docker-compose.yml`: first desktop runner target for long-running services.

## Quick Start
1) Install workspace dependencies: `npm install`.
2) Start the Wails desktop app: `npm --workspace @xallet/desktop-application run dev`.
3) Add or edit registry entries in `registry/services/*.xallet.json`.
4) Build the shared runtime catalog: `npm --workspace @xallet/runtime-core run compile`.
5) Copy `.env.example` to `.env` and set `TELEGRAM_BOT_TOKEN`, webhook URLs, and ports if needed.
6) Start desktop workloads with Compose. Examples:
   - WhatsApp: `docker compose up -d whatsapp-bot`
   - Telegram: `docker compose up -d telegram-bot`
   - Proof of Presence stack: `docker compose up --build`
7) Deploy the portable Telegram webhook bot:
   - Cloudflare Workers: `cd workloads/telegram-webhook-bot && npx wrangler deploy`
   - Vercel: `cd workloads/telegram-webhook-bot && npx vercel deploy --yes`

Default services exposed by the current Compose stack:
   - API: `http://localhost:8080`
   - Telegram bot: `http://localhost:3002`
   - WhatsApp bot (QR placeholder): `http://localhost:3003`

## Services
- `backend/compass/portal/`: Go API and webhook receiver for adapter events.
- `whatsapp-bot`: go-whatsapp-web-multidevice container with persisted session volume.
- `telegram-bot`: local Telegram Bot API container.
- `workloads/telegram-webhook-bot`: Cloudflare Worker / Vercel webhook adapter starter.
- `frontend/apps/native-mobile-application/`: React Native (Expo) app for mobile discovery.
- `frontend/apps/desktop-application/`: The Wails desktop interface for Xallet.
- `frontend/exts/web-browser-extensions/xallet-hub/`: The main "IDE" sidebar for browsers.
- `frontend/exts/web-browser-extensions/xallet-spoke-presence/`: Location-based discovery spoke.
- `frontend/exts/web-browser-extensions/xallet-spoke-notes/`: Personal notes and pinning spoke.
- `frontend/exts/safari-mobile-extensions/`: Xallet extensions for mobile Safari.
- `frontend/libs/browser-ext-sdk/`: Shared communication SDK for web browser extensions.
- `frontend/libs/runtime-core/`: Shared service manifests and host runtime contracts.
- `registry/services/*.xallet.json`: Dynamic services the desktop app reads at runtime.
- `relay` (WebSocket fan-out): `ws://localhost:4000/ws?session=<id>` and publish via `POST http://localhost:4000/publish` to push location events to clients.
- `ollama` (local AI helper): lightweight model `qwen2.5:0.5b` for non-location chat guidance.

## Getting Started with Browser Extensions
1.  Navigate to one of the extension folders:
    - `frontend/exts/web-browser-extensions/xallet-hub/`
    - `frontend/exts/web-browser-extensions/xallet-spoke-presence/`
    - `frontend/exts/web-browser-extensions/xallet-spoke-notes/`
    - `frontend/exts/web-browser-extensions/xallet-web-container-runtime/`
    - `frontend/exts/web-browser-extensions/xallet-spoke-nodepod-runtime/`
2.  Install dependencies: `npm install`.
3.  Start development mode: `npm run dev`.
4.  **How it works:**
    - Load the **Xallet Hub** first. Toggle the Sidebar with **Alt + X**.
    - Load the **Spokes**. They will automatically register with the Hub and appear in the sidebar.
    - Use the **WebContainer Runtime Spoke** to run browser-compatible workloads from the shared Xallet catalog.
    - Use the **Presence Spoke** by visiting Google Maps or a URL with `@lat,lng` to see nearby assets.
    - Use the **Notes Spoke** by clicking the extension icon to pin a note to your Hub.
    - Use the **NodePod Runtime Spoke** for browser-local Node workloads as that integration matures.
- `portal-dev` (optional): dev container running Air for live reload (`docker compose up portal-dev`, mounts `backend/`).

## Database migrations (goose)
1) Install goose once: `go install github.com/pressly/goose/v3/cmd/goose@latest`
2) Apply migrations: `goose -dir backend/migrations postgres "$DATABASE_URL" up` (or with envs: `GOOSE_DRIVER=postgres GOOSE_DBSTRING="$DATABASE_URL" goose -dir backend/migrations up`)
3) Create new migration: `goose -dir backend/migrations create <name> sql`
4) Goose env vars (optional): `GOOSE_DRIVER=postgres`, `GOOSE_DBSTRING=$DATABASE_URL`, `GOOSE_MIGRATION_DIR=backend/migrations`
5) If the DB doesn't exist, run `make db-init` then `make db-migrate` (uses the running `pgsql` + `portal` containers).

## Request a WhatsApp pairing code
Use the GoWA REST API to login your WhatsApp number with a pairing code:

```
python scripts/gowa_pair_code.py --phone 628912345678 --base-url ${WHATSAPP_BOT_BASE_URL:-http://localhost:3003}
```

Or via Docker/Make (uses the compose `scripts` service):

```
make gowa-pair-code PHONE=628912345678
```

`WHATSAPP_BOT_BASE_URL` already defaults to the local docker service (`http://whatsapp-bot:3000` in-compose, `http://localhost:3003` on host).

## Local AI assistant (Ollama)
- Service: `ollama` with model `qwen2.5:0.5b`
- Portal env: `OLLAMA_HOST` (default `http://ollama:11434`), `OLLAMA_MODEL` (default `qwen2.5:0.5b`)

## WebSocket relay (session → frontend)
- Service: `relay` (port `4000`)
- WebSocket: `ws://localhost:4000/ws?session=<sessionId>`
- Publish endpoint (HTTP POST): `http://localhost:4000/publish` with body:
  ```json
  { "session": "abc123", "payload": { "lat": -6.2, "lng": 106.8, "assets": [] } }
  ```
  All connected clients for that `session` receive the payload.

## Development Notes
- Dynamic service discovery: Xallet reads local registry manifests from `registry/services/*.xallet.json`. A manifest declares service metadata, capabilities, ports, health checks, and `runners` such as `local`, `cloudflare`, `vercel`, `web-extension`, or future target names.
- Dynamic host targets: `local` maps to the desktop host, while cloud/deploy runner keys such as `cloudflare`, `vercel`, `render`, `fly`, or `aws-lambda` are treated as registry-defined host targets rather than hardcoded runtime constants.
- Health endpoints: `/healthz` on each service.
- Adapter boundary: WhatsApp, Telegram, browser spokes, and local/cloud webhooks should capture events and capabilities, then hand normalized requests to Xallet. Profile/account resolution, authorization, routing, and persistent state belong to Xallet.
- Assets & locations: `POST /api/assets` with `{name, description, coordinates:[{lat,lng}]}` to register; `GET /api/assets?lat=...&lng=...&radius=250` returns assets within the radius (meters). Adapter webhooks (`/webhooks/telegram`, `/webhooks/whatsapp`) accept `{code?, providerUser?, location:{lat,lng}}`; first message should include a code to link the provider account, later messages can omit the code and rely on `providerUser`.
- Session persistence: WhatsApp session data stored in `whatsapp_data` Docker volume.
- Linking users to adapters: request a 6-digit code via `POST /api/auth/request-code` (or `/api/auth/login` with `{username,password}`), then send that code from Telegram/WhatsApp (include `providerUser`, e.g., handle or phone). The server links the provider identifier to the username; subsequent location shares can omit the code. (Stubbed, in-memory only.)
- Supabase schema: `supabase/schema.sql` defines `app_users`, `link_codes`, `provider_identifiers`, `assets`, `asset_locations`, and a `nearby_assets` helper. Apply with `psql "$DATABASE_URL" -f supabase/schema.sql` using the Supabase local credentials in `.env`.
- Backend now uses Postgres (Supabase) for users/codes/identifiers/assets. Ensure the Supabase DB is running (see `.env` for ports) before calling API endpoints.
