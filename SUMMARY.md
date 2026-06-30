# Project Summary: Xallet

## Overview

Xallet is a cross-host service orchestration runtime.

It is being built first for:

- **Desktop app:** local Compose/process supervisor for long-running services.
- **Browser extensions:** Hub plus runtime spokes for WebContainer/NodePod-compatible workloads.

The location-based Proof of Presence app remains in the repository as an example Xallet workload.

## Current Architecture

### Shared Runtime

- `frontend/libs/runtime-core`: service manifests, host capability types, and runtime state helpers.
- Workloads declare desktop and browser-extension drivers from the same catalog.

### Desktop

- `frontend/apps/desktop-application`: Vite/React desktop control surface scaffold.
- Desktop workload drivers currently resolve to Docker Compose commands or local process commands.
- `docker-compose.yml` is the first desktop runner target.

### Browser Extensions

- `frontend/exts/web-browser-extensions/xallet-hub`: browser sidebar and spoke registry.
- `frontend/exts/web-browser-extensions/xallet-web-container-runtime`: WebContainer workload host.
- `frontend/exts/web-browser-extensions/xallet-spoke-nodepod-runtime`: NodePod runtime spoke scaffold.
- `frontend/libs/browser-ext-sdk`: Hub/spoke messaging SDK.

### Backend Workloads

- `backend/compass`, `backend/internal`, `backend/pager`, `backend/mirror`: existing Proof of Presence and bot-facing services.
- `backend/figurate`: placeholder Figurate service for the desktop workload catalog.

## Initial Workloads

- WhatsApp Headless: desktop Compose service.
- Telegram Headless: desktop Compose service.
- Bot Builder: browser WebContainer and future desktop process workload.
- Figurate Service: desktop Compose profile and browser WebContainer workload.
- Proof of Presence: desktop Compose workload containing the existing location/radar/portal stack.

## Next Decisions

- Choose the native desktop shell: Tauri, Electron, Wails, or a custom Go tray/controller.
- Define the desktop host bridge API for extension/mobile control.
- Decide whether Telegram account automation uses `paul-nameless/tg`, `telegram-bot-api`, or both as separate workload manifests.
- Replace placeholder Figurate with the real service implementation.
