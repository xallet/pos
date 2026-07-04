# Repository Guidelines

## Product Frame
- Xallet is a gateway console for personal accounts, profiles, data, services, and user-authorized actions.
- Treat WhatsApp, Telegram, browser extensions, local scripts, webhooks, and model runtimes as adapters into Xallet.
- Xallet should own profile/account identity, provider links, authorization, routing, runtime placement, and persistent state.
- Prefer local runtimes for private account sessions, browser/device context, files, and local models. Prefer cloud runtimes for durable webhooks, APIs, and always-on integrations.

## Project Structure & Modules
- `backend/`: Go services, runtime supervision, account-linking, pager, mirror, and Proof of Presence APIs.
- `backend/xalletd/`: local runtime daemon entrypoint.
- `backend/compass/`: current Proof of Presence, radar, portal, pins, and migration code.
- `frontend/apps/desktop-application/`: Wails + React/Vite desktop gateway console.
- `frontend/apps/native-mobile-application/`: Expo mobile client for discovery and remote control.
- `frontend/exts/web-browser-extensions/`: Xallet Hub and spoke extensions for browser capabilities and runtimes.
- `frontend/libs/runtime-core/`: shared manifest, registry, host capability, and runtime state types.
- `frontend/libs/browser-ext-sdk/`: Hub/spoke messaging SDK.
- `registry/services/`: service manifests loaded by the desktop/runtime hosts.
- `registry/schemas/`: JSON schema for service manifests.
- `workloads/`: portable workload starters such as the Telegram webhook bot and local script runner.
- `docker-compose.yml`: local stack wiring desktop-runner services.

## Build, Test, and Development Commands
- Install JS workspace deps: `npm install`.
- Build all JS workspaces: `npm run build`.
- Build shared runtime catalog/types: `npm --workspace @xallet/runtime-core run compile`.
- Start the desktop app: `npm --workspace @xallet/desktop-application run dev`.
- Go services: run or build from the relevant package, for example `cd backend && go build ./...`.
- Docker stack: `docker compose up --build` from repo root; stop with `docker compose down`.
- Desktop workloads:
  - WhatsApp runtime: `docker compose up -d whatsapp-bot`
  - Telegram runtime: `docker compose up -d telegram-bot`
  - Full local stack: `docker compose up --build`
- Health checks: `GET /healthz` on services that expose it.

## Service And Routing Conventions
- Registry manifests in `registry/services/*.xallet.json` describe adapters and workloads: metadata, capabilities, secrets, ports, health checks, and runner targets.
- Do not hardcode cloud provider host names in runtime code. Use manifest runner keys as dynamic host targets; prefer the generic `deploy-command` driver for new cloud providers unless a provider-specific driver is truly needed.
- Keep adapters replaceable. Adapter code should capture events or expose capabilities, then hand normalized requests to Xallet.
- Keep profile/account resolution, permission checks, action routing, and persistent state inside Xallet-owned backend/runtime modules.
- Account-linking flows use `POST /api/auth/request-code` or `/api/auth/login`, then provider messages include `{code?, providerUser?, location?}` for linking and subsequent routing.
- Existing asset/location endpoints are part of the Proof of Presence workload: `POST /api/assets` and `GET /api/assets?lat=...&lng=...&radius=250`.

## Coding Style & Naming
- Go: run `gofmt`; keep handlers small and route adapter-specific logic through clear interfaces where possible.
- TypeScript/React: keep strict types; components in PascalCase, hooks/utilities in camelCase.
- Service manifests: use stable lowercase IDs, explicit capability strings, and runner messages that explain why a target is local, cloud, browser, or unsupported.
- CSS: keep UI dense, functional, and consistent with the desktop console style. Avoid decorative rewrites unrelated to the task.
- Avoid hard-coded secrets; use env keys and registry `secrets` metadata.

## Testing Guidelines
- Add Go unit tests alongside code (`*_test.go`), preferably table-driven.
- For runtime/service manifest changes, compile `@xallet/runtime-core` and run relevant Go tests.
- For frontend console changes, run the owning workspace build when dependencies are installed.
- For location/account-linking flows, mock provider users, geolocation, and API responses to keep tests deterministic.
- Before pushing infrastructure-facing changes, verify `docker compose up --build` still builds when practical.

## Commit & PR Guidelines
- Use Conventional Commit prefixes (`feat:`, `fix:`, `chore:`, `docs:`, `refactor:`). Scope when clear, for example `feat(runtime): add gateway route metadata`.
- Keep commits small and focused; include notes on migrations, API contracts, or manifest schema changes in the body.
- PRs should describe intent, list main changes, and mention verification commands such as `npm run build`, `go test ./...`, or `docker compose up --build`.
- Attach screenshots/GIFs for UX-facing desktop, mobile, or extension work.

## Environment & Operations
- Copy `.env.example` to `.env` when present and fill only local/dev values. Never commit real tokens, private sessions, or QR exports.
- WhatsApp session persists in the `whatsapp_data` volume; remove the volume only when intentionally forcing re-auth.
- Telegram webhook targets should be configurable through env or registry metadata.
- Adjust search radius via `DEFAULT_RADIUS_METERS` where the Proof of Presence workload uses it.
- Database migrations live under the backend/compass migration path currently in the repo; apply them against the configured Postgres/Supabase instance before using persistence-backed APIs.
