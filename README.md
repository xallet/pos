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
- Asset lookup stub: `/api/assets?lat=...&lng=...` returns sample payloads; replace with real geospatial lookups.
- Session persistence: WhatsApp session data stored in `whatsapp_data` Docker volume.
