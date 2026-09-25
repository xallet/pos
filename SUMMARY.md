# Project Summary: Xallet

## Overview

Xallet is a wallet for digital life: a cross-host control and command center
for digital accounts, provider identities, account data, and action routing.

It is library-first software: the Kernel, protocols, transports, SDKs, and
extension contracts are reusable artifacts. The included daemon and CLI are
reference headless distributions composed from those artifacts.

Xallet's distribution outputs are application libraries and composable
binaries. Applications can embed the libraries; operators and applications can
run the Node, client, Interface, and Package binaries over the same contracts.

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

- `src/lib/runtime-core`: service manifests, registry source, host capability types, and runtime state helpers.
- Workloads declare host and browser-extension drivers from the same catalog.
- `infra/registry/services/*.xallet.yaml`: development registry entries loaded by `xalletd`.
- `infra/registry/schemas/xallet-service.schema.json`: JSON schema for service manifests.
- `doc/node-runtime-architecture.md`: role and placement model for device and
  remote nodes with capability-driven behavior.
- `doc/plans/virtual-machine-runtime-roadmap.md`: xalletd supervises process,
  OCI, and virtual-machine workloads; switchable qemu/vz/utm adapters.
- `doc/plans/disk-runtime-roadmap.md`: disks as a first-class control-plane
  resource, including remote/cloud drives (NetDrive capability) mountable as
  disks for packages, containers, and virtualisers.

### Reference Headless Distribution

- `backend/cmd/xalletd` is the independently installed daemon and is supervised
  by the operating system.
- `backend/cmd/xallet` is the headless client for setup, observation, Pocket
  submission, actions, and Operation tracking.
- `xalletd` directly manages OCI workload lifecycle across Docker, Podman, and
  Apple Container; clients never own that lifecycle.
- Xallet does not build or ship an official desktop application. Applications
  may compose its libraries directly or join a distribution as independent
  Link peers over the public contracts.

### Browser Extensions

- `frontend/exts/browser-extension`: browser link node, peer sidebar, and spoke registry.
- `frontend/mods/xallet-web-container-runtime`: WebContainer workload peer.
- `frontend/mods/xallet-spoke-nodepod-runtime`: NodePod runtime spoke scaffold.
- `frontend/libs/browser-ext-sdk`: Hub/spoke messaging SDK.

### Backend Workloads

- `backend/internal/runtime`: active Go runtime core for registry loading, host/workload state, supervision, HTTP API, and future entity sync.
- `backend/cmd/xalletd`: canonical Xallet daemon entrypoint for headless device and remote host nodes; `bin/build-daemon.mjs` builds this command.
- `workloads/telegram-webhook-bot`: portable Telegram webhook adapter for Cloudflare Workers and Vercel.

## Initial Workloads

- WhatsApp Headless: managed OCI adapter for local WhatsApp session state and event routing.
- Telegram Headless: managed OCI adapter for Telegram bot/account automation.
- Browser Use: browser capability adapter for tab, DOM, extraction, script, and screenshot actions.
- Browser Route Handler Starter: browser WebContainer starter for lightweight action handlers.
- Telegram Webhook Adapter: Cloudflare Worker and Vercel deployment target.
- Local Script Runner: desktop action runtime for local automation.
- Local Model Runtimes: Ollama and llama.cpp local inference services.

## Next Decisions

- Complete the headless Package, Packet, Pack, Pocket, and policy flows through
  the CLI and stable interface contracts.
- Define node identity, entity membership, trust level, and sync cursor storage.
- Define the first durable profile/account/routing API shape.
- Decide whether Telegram account automation uses `paul-nameless/tg`, `telegram-bot-api`, or both as separate workload manifests.
- Add external-repo workload registration for services such as Figurate.
