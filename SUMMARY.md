# Project Summary: Xallet

## Overview

Xallet is a wallet for digital life: a cross-host control and command center
for digital accounts, provider identities, account data, and action routing.

Its primary job is to let an entity connect social accounts, financial accounts,
browser profiles, storage accounts, and other provider accounts, then serve as
the route point between those providers and approved services that want to send
or receive data on the entity's behalf.

It is being built first for:

- **Desktop app:** Wails native shell for private account sessions, local
  provider adapters, Compose/process supervision, and device-local data.
- **Browser extensions:** Hub plus spokes for browser accounts, page context,
  browser-local capabilities, and account-aware routes.
- **Cloud targets:** portable webhook/API workloads for provider integrations
  that do not need local-only session state.

The old location-based Proof of Presence backend has been removed from the active runtime. Future location or profile workflows should be added as explicit registry workloads or control-plane features.

## Product Model

- Xallet owns entity/profile identity, provider account links,
  authorization, routing, audit, and runtime placement.
- WhatsApp, Telegram, financial connectors, browser spokes, local scripts, and
  webhook services are adapters into Xallet.
- Account routes connect provider events, account data requests, or action
  requests to approved services under scoped grants.
- Local runtimes handle private account sessions, browser state, files, local
  models, and device context.
- Cloud runtimes handle durable APIs, webhooks, background jobs, and always-on
  integrations.

## Current Architecture

### Shared Runtime

- `frontend/libs/runtime-core`: service manifests, host capability types, and runtime state helpers.
- Workloads declare desktop and browser-extension drivers from the same catalog.
- `registry/services/*.xallet.json`: local registry entries loaded dynamically by the Wails desktop host.
- `registry/schemas/xallet-service.schema.json`: JSON schema for service manifests.

### Desktop

- `frontend/apps/desktop-application`: Wails desktop app with a React/Vite frontend and Go host bridge.
- Desktop services are read dynamically from the local registry and rendered as target runners.
- `docker-compose.yml` is the first desktop runner target.

### Browser Extensions

- `frontend/exts/web-browser-extensions/xallet-hub`: browser sidebar and spoke registry.
- `frontend/exts/web-browser-extensions/xallet-web-container-runtime`: WebContainer workload host.
- `frontend/exts/web-browser-extensions/xallet-spoke-nodepod-runtime`: NodePod runtime spoke scaffold.
- `frontend/libs/browser-ext-sdk`: Hub/spoke messaging SDK.

### Backend Workloads

- `backend/internal/runtime`: active Go runtime core for registry loading, host/workload state, supervision, and HTTP API.
- `backend/xalletd`: local runtime daemon entrypoint.
- `workloads/telegram-webhook-bot`: portable Telegram webhook adapter for Cloudflare Workers and Vercel.

## Initial Workloads

- WhatsApp Headless: desktop Compose adapter for local WhatsApp session state and event routing.
- Telegram Headless: desktop Compose adapter for Telegram bot/account automation.
- Browser Use: browser capability adapter for tab, DOM, extraction, script, and screenshot actions.
- Browser Route Handler Starter: browser WebContainer starter for lightweight action handlers.
- Telegram Webhook Adapter: Cloudflare Worker and Vercel deployment target.
- Local Script Runner: desktop action runtime for local automation.
- Local Model Runtimes: Ollama and llama.cpp local inference services.

## Next Decisions

- Expand the Wails host bridge API for extension/mobile control.
- Define the first durable profile/account/routing API shape.
- Decide whether Telegram account automation uses `paul-nameless/tg`, `telegram-bot-api`, or both as separate workload manifests.
- Add external-repo workload registration for services such as Figurate.
