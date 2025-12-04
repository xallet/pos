# Repository Guidelines

## Project Structure & Modules
- `backend/`: Go HTTP API and webhooks for bots.
- `services/whatsapp-bot/` and `services/telegram-bot/`: Go bot services (Docker-built) for WhatsApp (go-whatsapp-web-multidevice) and Telegram.
- `frontend/`: Ionic + Vue client (Vite) for location-based asset discovery.
- `docker-compose.yml`: Local stack wiring bots and API; `.env.example` lists required variables.
- `.gitignore` excludes node modules, Go artifacts, env files, and editor noise.

## Build, Test, and Development Commands
- Install frontend deps: `cd frontend && npm install`.
- Frontend dev server: `npm run dev` (proxy to API at `:8080`), build with `npm run build`.
- Go services (local): `cd backend && go run .`; similar for each bot service. Build binaries with `go build .`.
- Docker stack: `docker compose up --build` from repo root; stops with `docker compose down`.
- Health checks: `GET /healthz` on `api`, `telegram-bot`, and `whatsapp-bot` containers.
- Assets: `POST /api/assets` (JSON with `name`, `description`, `coordinates:[{lat,lng}]`), query with `GET /api/assets?lat=...&lng=...&radius=250`. Webhooks `/webhooks/telegram` and `/webhooks/whatsapp` accept `{code?, providerUser?, location:{lat,lng}}`; first message should include a code to link the provider account, later messages can omit the code and rely on `providerUser`.
- Login-to-bot link: request a code with `POST /api/auth/request-code` (or `/api/auth/login` with `{username,password}`), then send the code from Telegram/WhatsApp along with the provider handle/phone to establish the link. Subsequent location shares can skip the code.
- Backend persistence: Postgres (Supabase) is required; ensure the DB is running and the schema applied (`psql "$DATABASE_URL" -f supabase/schema.sql`) before using the API.

## Coding Style & Naming
- Go: standard `gofmt`; keep handlers small and pure where possible. Package names lowercase, file names snake_case.
- Vue/Ionic: TypeScript strict mode on; components in PascalCase, composables/hooks in camelCase. Use script setup.
- CSS: prefer Ionic variables in `src/theme/variables.css`; co-locate component styles (scoped).
- Avoid hard-coded secrets; reference env keys (see `.env.example`).

## Testing Guidelines
- Add Go unit tests alongside code (`*_test.go`); prefer table-driven tests.
- Frontend: add component tests with your preferred runner (Vitest/Playwright) once configured; place near components.
- For location flows, mock geolocation and API responses to keep tests deterministic.
- Before pushing, verify `docker compose up` builds successfully (even if bots still stubbed).

## Commit & PR Guidelines
- Use Conventional Commit prefixes (`feat:`, `fix:`, `chore:`, `docs:`, `refactor:`). Scope when clear (`feat(bot): qr session bootstrap`).
- Keep commits small and focused; include notes on migrations or API contract updates in the body.
- PRs: describe intent, list main changes, and mention how to run/verify (`docker compose up --build`, `npm run dev`). Attach screenshots/GIFs for UX-facing work.

## Environment & Operations
- Copy `.env.example` to `.env` and fill bot tokens/URLs. Never commit real tokens or QR exports.
- WhatsApp session persists in `whatsapp_data` volume; remove volume to force re-auth.
- Telegram webhook target defaults to `http://api:8080/webhooks/telegram`; override via env if deploying elsewhere.
- Adjust search radius via `DEFAULT_RADIUS_METERS` (default 250m).
- Supabase: schema lives in `supabase/schema.sql` (users, link codes, provider identifiers, assets, asset locations, nearby-assets helper). Apply with `psql "$DATABASE_URL" -f supabase/schema.sql` against the local Supabase instance.
