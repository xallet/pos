# Xallet

Location-based collectibles delivered via WhatsApp and Telegram bots, with a Go backend and Ionic + Vue client.

## Quick Start
1) Copy `.env.example` to `.env` and set `TELEGRAM_BOT_TOKEN`, webhook URLs, and ports if needed.  
2) Start the stack: `docker compose up --build`. Services exposed on:
   - API: `http://localhost:8080`
   - Telegram bot: `http://localhost:3002`
   - WhatsApp bot (QR placeholder): `http://localhost:3003`
3) Frontend: `cd frontend && npm install && npm run dev` (proxy to API at `:8080`).

## Services
- `backend/portal/`: Go API and webhook receiver for bots.
- `services/telegram-bot/`: Go Telegram bot container (webhook stub wired to API).
- `services/whatsapp-bot/`: Go WhatsApp bot container using go-whatsapp-web-multidevice (QR/session stub).
- `frontend/apps/native-mobile-application/`: React Native (Expo) app for mobile discovery.
- `frontend/apps/desktop-application/`: The desktop interface for Xallet.
- `frontend/exts/web-browser-extensions/xallet-hub/`: The main "IDE" sidebar for browsers.
- `frontend/exts/web-browser-extensions/xallet-spoke-presence/`: Location-based discovery spoke.
- `frontend/exts/web-browser-extensions/xallet-spoke-notes/`: Personal notes and pinning spoke.
- `frontend/exts/safari-mobile-extensions/`: Xallet extensions for mobile Safari.
- `frontend/libs/browser-ext-sdk/`: Shared communication SDK for web browser extensions.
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
    - Use the **Presence Spoke** by visiting Google Maps or a URL with `@lat,lng` to see nearby assets.
    - Use the **Notes Spoke** by clicking the extension icon to pin a note to your Hub.
    - Use the **WebContainer Runtime Spoke** by opening the Xallet Hub sidebar and typing commands in the terminal.
    - Use the **Nodepod Runtime Spoke** similarly, but note it's a simulated environment for now.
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
- Health endpoints: `/healthz` on each service.
- Assets & locations: `POST /api/assets` with `{name, description, coordinates:[{lat,lng}]}` to register; `GET /api/assets?lat=...&lng=...&radius=250` returns assets within the radius (meters). Bot webhooks (`/webhooks/telegram`, `/webhooks/whatsapp`) accept `{code?, providerUser?, location:{lat,lng}}`; first message should include a code to link the provider account, later messages can omit the code and rely on `providerUser`.
- Session persistence: WhatsApp session data stored in `whatsapp_data` Docker volume.
- Linking users to bots: request a 6-digit code via `POST /api/auth/request-code` (or `/api/auth/login` with `{username,password}`), then send that code from Telegram/WhatsApp (include `providerUser`, e.g., handle or phone). The server links the provider identifier to the username; subsequent location shares can omit the code. (Stubbed, in-memory only.)
- Supabase schema: `supabase/schema.sql` defines `app_users`, `link_codes`, `provider_identifiers`, `assets`, `asset_locations`, and a `nearby_assets` helper. Apply with `psql "$DATABASE_URL" -f supabase/schema.sql` using the Supabase local credentials in `.env`.
- Backend now uses Postgres (Supabase) for users/codes/identifiers/assets. Ensure the Supabase DB is running (see `.env` for ports) before calling API endpoints.
