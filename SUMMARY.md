# Project Summary: Xallet

## Overview

Xallet is a cross-host gateway console for personal accounts, profiles, data, and action routing.

It is being built first for:

- **Desktop app:** Wails native shell for local Compose/process supervision, private account sessions, and device-local runtimes.
- **Browser extensions:** Hub plus runtime spokes for WebContainer/NodePod-compatible workloads and browser capabilities.
- **Cloud targets:** portable webhook/API workloads for integrations that do not need local-only session state.

The old location-based Proof of Presence backend has been removed from the active runtime. Future location or profile workflows should be added as explicit registry workloads or control-plane features.

## Product Model

- Xallet owns profile/account identity, provider links, authorization, routing, and runtime placement.
- WhatsApp, Telegram, browser spokes, local scripts, and webhook services are adapters into Xallet.
- Local runtimes handle private sessions, browser state, files, local models, and device context.
- Cloud runtimes handle durable APIs, webhooks, background jobs, and always-on integrations.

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
