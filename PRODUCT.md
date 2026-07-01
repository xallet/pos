# Xallet

**Xallet** is a portable service orchestrator for personal infrastructure, bots, agents, and local-first apps.

The goal is to give users one control surface that can run workloads wherever the host allows:

- **Desktop:** a Wails-based native host similar in spirit to OrbStack or Docker Desktop. It can start Docker Compose services, local processes, headless browser/account sessions, databases, queues, and long-running bot runtimes.
- **Browser extension:** a browser-native host that can run WebContainer or NodePod-compatible workloads, and can control desktop/remote runners for workloads that need native capabilities.
- **Mobile:** a constrained host and controller for portable workloads, location workflows, and remote runners.

The existing Proof of Presence features are now a workload inside Xallet, not the whole product.

## Workload Model

Xallet workloads are described as service manifests in `@xallet/runtime-core`.

Each manifest declares:

- the workload identity, category, capabilities, secrets, ports, and health checks;
- which hosts can run it;
- the driver each host should use, such as Docker Compose, local process, WebContainer, NodePod, or remote control.

Initial workloads include:

- WhatsApp Headless
- Telegram Headless
- Bot Builder
- Figurate Service
- Proof of Presence

## Desktop First

The desktop app is the primary execution host. It uses Wails with a Go backend and React/Vite frontend, and should provide:

- service catalog and workload install/start/stop flows;
- Docker/Compose orchestration;
- local process supervision;
- account session management for WhatsApp, Telegram, and similar services;
- logs, health checks, ports, secrets, and persistent volumes;
- an API bridge that browser extensions and mobile clients can control.

## Browser Extension First

The browser extension host is the lightweight runtime and control plane. It should provide:

- Xallet Hub sidebar for active spokes;
- WebContainer runtime for browser-compatible Node services;
- NodePod runtime for browser-local Node workloads where supported;
- spoke SDK for extension modules to register state and UI with the Hub;
- remote-control path for desktop-only workloads.

## Product Direction

Xallet should feel like Terraform plus OrbStack for everyday user-owned services: define what should exist, run it on the best available host, inspect it, and expose it to other Xallet modules.
