# Project Summary: Xallet

## Overview

Xallet is a cross-host service orchestration runtime.

It is being built first for:

- **Desktop app:** Wails native shell for local Compose/process supervision.
- **Browser extensions:** Hub plus runtime spokes for WebContainer/NodePod-compatible workloads.

The location-based Proof of Presence app remains in the repository as an example Xallet workload.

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

- `backend/compass`, `backend/internal`, `backend/pager`, `backend/mirror`: existing Proof of Presence and bot-facing services.
- `workloads/telegram-webhook-bot`: portable webhook bot starter for Cloudflare Workers and Vercel.

## Initial Workloads

- WhatsApp Headless: desktop Compose service.
- Telegram Headless: desktop Compose service.
- Bot Builder: browser WebContainer and future desktop process workload.
- Telegram Webhook Bot: Cloudflare Worker and Vercel deployment target.
- Proof of Presence: desktop Compose workload containing the existing location/radar/portal stack.

## Next Decisions

- Expand the Wails host bridge API for extension/mobile control.
- Decide whether Telegram account automation uses `paul-nameless/tg`, `telegram-bot-api`, or both as separate workload manifests.
- Add external-repo workload registration for services such as Figurate.
