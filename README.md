# Jangolova

Location-based collectibles delivered via WhatsApp and Telegram bots, with a Go backend and Ionic + Vue client.

## Quick Start
1) Copy `.env.example` to `.env` and set `TELEGRAM_BOT_TOKEN`, webhook URLs, and ports if needed.  
2) Start the stack: `docker compose up --build`. Services exposed on:
   - API: `http://localhost:8080`
   - Telegram bot: `http://localhost:3002`
   - WhatsApp bot (QR placeholder): `http://localhost:3003`
3) Frontend: `cd frontend && npm install && npm run dev` (proxy to API at `:8080`).

## Services
- `backend/`: Go API and webhook receiver for bots.
- `services/telegram-bot/`: Go Telegram bot container (webhook stub wired to API).
- `services/whatsapp-bot/`: Go WhatsApp bot container using go-whatsapp-web-multidevice (QR/session stub).
- `frontend/`: Ionic + Vue app for asset discovery and pickup flows.

## Development Notes
- Health endpoints: `/healthz` on each service.
- Assets & locations: `POST /api/assets` with `{name, description, coordinates:[{lat,lng}]}` to register; `GET /api/assets?lat=...&lng=...&radius=250` returns assets within the radius (meters). Bot webhooks (`/webhooks/telegram`, `/webhooks/whatsapp`) accept `{location:{lat,lng}}` and return nearby assets.
- Session persistence: WhatsApp session data stored in `whatsapp_data` Docker volume.
- Linking users to bots: a simple login stub issues a 6-digit code via `POST /api/auth/login` with `{username,password}`. Include that code in bot location payloads to associate lookups to a user (no real auth/persistence yet).
