# Xallet

**Xallet** is a gateway console for personal infrastructure: accounts, profiles, data, services, bots, agents, and local-first apps.

The goal is to give users one control surface that can manage profile/account state, expose local and cloud capabilities, and route user-authorized actions wherever the host allows:

- **Desktop:** a Wails-based native host similar in spirit to OrbStack or Docker Desktop. It can start Docker Compose services, local processes, headless browser/account sessions, databases, queues, and long-running bot runtimes.
- **Browser extension:** a browser-native host that can run WebContainer or NodePod-compatible workloads, and can control desktop/remote runners for workloads that need native capabilities.
- **Cloud:** a durable API/webhook/deployment surface for integrations that do not require private local sessions.
- **Mobile:** a constrained host and controller for portable workloads, location workflows, account/profile control, and remote runners.

The old Proof of Presence backend has been removed from the active runtime. Location and profile workflows should return only as explicit registry workloads or gateway control-plane features.

## Gateway Model

Xallet owns the control-plane layer:

- profile records, provider identities, account links, link codes, and session metadata;
- policy about which adapter or workload can access which profile/account data;
- routing rules that turn incoming events into calls to the right local or cloud service;
- runtime placement, so private sessions and device/browser state stay local while portable webhooks and APIs can run in the cloud.

Adapters are intentionally replaceable. WhatsApp, Telegram, browser spokes, local scripts, serverless webhooks, and future connectors should capture intent or expose a capability, then pass the request into Xallet for identity resolution, permission checks, and routing.

## Workload Model

Xallet workloads are described as service manifests in `@xallet/runtime-core`.
The desktop host reads local registry manifests from `registry/services/*.xallet.json`; the same shape can later be backed by a remote registry or marketplace.

Each manifest declares:

- the workload identity, category, capabilities, secrets, ports, and health checks;
- which runners/targets can run it;
- the driver each target should use, such as Docker Compose, local process, WebContainer, NodePod, Cloudflare Workers, Vercel, or remote control.

Initial workloads include:

- WhatsApp Headless
- Telegram Headless
- Browser Route Handler Starter
- Telegram Webhook Adapter
- Browser Use
- Local Script Runner
- Local Model Runtimes

## Desktop First

The desktop app is the primary execution host. It uses Wails with a Go backend and React/Vite frontend, and should provide:

- service catalog and workload install/start/stop flows;
- Docker/Compose orchestration;
- provider deploy targets such as Cloudflare Workers and Vercel for serverless webhook services;
- local process supervision;
- account session management for WhatsApp, Telegram, and similar services;
- profile/account linking and routing controls;
- logs, health checks, ports, secrets, and persistent volumes;
- an API bridge that browser extensions and mobile clients can control.

## Browser Extension First

The browser extension host is the lightweight runtime and browser capability surface. It should provide:

- Xallet Hub sidebar for active spokes;
- WebContainer runtime for browser-compatible Node services;
- NodePod runtime for browser-local Node workloads where supported;
- spoke SDK for extension modules to register state and UI with the Hub;
- remote-control path for desktop-only workloads;
- browser context and automation capabilities that can be routed through Xallet.

## Cloud Runtime

Cloud workloads should be used when the action does not require a private local session, device-local file, or active browser context. They are good targets for:

- webhook receivers;
- stateless action handlers;
- durable APIs and background jobs;
- connectors that should stay reachable while the user's desktop is offline.

Cloud services should still treat Xallet as the authority for profile/account context and routing decisions.

## Product Direction

Xallet should feel like Terraform plus OrbStack for everyday user-owned services: define what should exist, run it on the best available host, inspect it, and route account/profile-backed actions to other Xallet modules.
