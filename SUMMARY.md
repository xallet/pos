# Project Summary: Xallet

## Overview

Xallet is a wallet for digital life: a cross-host control and command center
for digital accounts, provider identities, account data, and action routing.

Its primary job is to let an entity connect social accounts, financial accounts,
browser profiles, storage accounts, and other provider accounts, then serve as
the route point between those providers and approved services that want to send
or receive data on the entity's behalf.

It is being built first as a multi-role entity node graph:

- **Host nodes:** macOS, Windows, Linux, and cloud/server runtimes that run the
  Xallet shell.
- **Link nodes:** browser extensions, iOS app surfaces, and provider context
  bridges.
- **Sync nodes:** third-party or first-party store-and-forward replicas for
  durable webhooks, public APIs, background routes, and store-and-forward sync.
- Nodes may combine roles; desktop and cloud commonly run as `host + sync`.
- **Placement:** `device` or `remote`.
- **Capabilities:** behavior markers such as `core.runtime`,
  `workload.supervision`, `browser.context`, `browser.index`, and
  `sync.storeForward`.
- **Features:** service-level domain behavior, such as policy indexing or
  privacy monitoring, built on top of primitive capabilities.

The old location-based Proof of Presence backend has been removed from the active runtime. Future location or profile workflows should be added as explicit registry workloads or control-plane features.

## Product Model

- Xallet owns entity/profile identity, provider account links,
  authorization, routing, audit, and runtime placement.
- Xallet owns entity node membership: all nodes should know they belong to the
  same entity and sync through explicit cursors, grants, and append-only
  control-plane events.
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

- `lib/runtime-js`: service manifests, registry source, host capability types, and runtime state helpers.
- Workloads declare desktop and browser-extension drivers from the same catalog.
- `infra/registry/services/*.xallet.yaml`: development registry entries loaded by `xalletd`; the Tauri desktop host consumes the daemon catalog API.
- `infra/registry/schemas/xallet-service.schema.json`: JSON schema for service manifests.
- `doc/node-runtime-architecture.md`: role and placement model for device and
  remote nodes with capability-driven behavior.
- `doc/plans/virtual-machine-runtime-roadmap.md`: xalletd supervises process,
  OCI, and virtual-machine workloads; switchable qemu/vz/utm adapters.
- `doc/plans/disk-runtime-roadmap.md`: disks as a first-class control-plane
  resource, including remote/cloud drives (NetDrive capability) mountable as
  disks for packages, containers, and virtualisers.

### Desktop

- `pkg/frontend/apps/desktop`: Tauri desktop app with a React/Vite
  frontend and Rust command layer for the device host interface.
- The desktop app starts or connects to the Go `xalletd` runtime over its
  loopback HTTP API; the Tauri shell does not embed the Go runtime.
- Desktop services are read dynamically from the local registry and rendered as target runners.
- `xalletd` directly manages OCI workload lifecycle across Docker, Podman, and
  Apple Container; there is no Compose execution layer.

### Browser Extensions

- `pkg/frontend/apps/web`: browser link node, peer sidebar, and spoke registry.
- `pkg/frontend/mods/xallet-web-container-runtime`: WebContainer workload peer.
- `pkg/frontend/mods/xallet-spoke-nodepod-runtime`: NodePod runtime spoke scaffold.
- `pkg/frontend/exts/browser-ext`: Hub/spoke messaging SDK.
- `pkg/frontend/exts/link`: portable Link client SDK for app-integrated peers.
- `pkg/frontend/exts/mobile`: unified `@xallet/mobile` package containing
  the primary iOS/Android engines, portable contracts, Expo shims for Link,
  Nearby, keyboard and share, plus an Expo config plugin for the iOS extension
  targets.
- `pkg/frontend/exts/passport` and `pkg/frontend/exts/nearby`:
  portable capability workflows and contracts.
- `lib/runtime-js`: shared JavaScript runtime and protocol types.
- Mobile delivery is SDK-first. Xallet does not maintain a first-party mobile
  app; consuming apps provide their own framework, UI, lifecycle, and platform
  composition.

### Backend Workloads

- `pkg/backend/internal/runtime`: active Go runtime core for registry loading, host/workload state, supervision, HTTP API, and future entity sync.
- `pkg/backend/cmd/xalletd`: canonical Xallet daemon entrypoint for headless device and remote host nodes; `bin/build-daemon.mjs` builds this command.
- `infra/workloads/telegram-webhook-bot`: portable Telegram webhook adapter for Cloudflare Workers and Vercel.

## Initial Workloads

- WhatsApp Headless: managed OCI adapter for local WhatsApp session state and event routing.
- Telegram Headless: managed OCI adapter for Telegram bot/account automation.
- Browser Use: browser capability adapter for tab, DOM, extraction, script, and screenshot actions.
- Browser Route Handler Starter: browser WebContainer starter for lightweight action handlers.
- Telegram Webhook Adapter: Cloudflare Worker and Vercel deployment target.
- Local Script Runner: desktop action runtime for local automation.
- Local Model Runtimes: Ollama and llama.cpp local inference services.

## Next Decisions

- Complete the Tauri host bridge and move Nearby session ownership behind the
  `xalletd` API.
- Define node identity, entity membership, trust level, and sync cursor storage.
- Define the first durable profile/account/routing API shape.
- Decide whether Telegram account automation uses `paul-nameless/tg`, `telegram-bot-api`, or both as separate workload manifests.
- Add external-repo workload registration for services such as Figurate.
