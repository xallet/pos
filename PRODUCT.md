# Xallet

**Xallet** is a wallet for digital life: a control and command center for
digital accounts, provider identities, account data, and user-authorized
actions.

The goal is to let an entity connect social accounts, financial accounts,
browser profiles, storage accounts, and other provider accounts once, then use
Xallet as the route point between those providers and any approved service that
wants to send or receive data on the entity's behalf.

Xallet is still built across multiple hosts, but those hosts exist to support
the account wallet and routing model:

- **Desktop:** a Wails-based native host for private account sessions, local
  provider adapters, Compose services, local processes, and device-local data.
- **Browser extension:** a browser-native host for browser accounts, page
  context, browser-local capabilities, and account-aware spokes.
- **Cloud:** a durable API/webhook/deployment surface for provider integrations
  and services that do not require private local sessions.
- **Mobile:** a constrained host and controller for account/profile control,
  user approvals, portable routes, and device-local capabilities.

The old Proof of Presence backend has been removed from the active runtime.
Location and profile workflows should return only when they are explicit
provider adapters, account routes, or wallet control-plane features.

## Gateway Model

Xallet owns the digital-account control plane:

- entity profiles, provider identities, account links, link codes, and session
  metadata;
- policy about which adapter, hook, workload, or external service can access
  which account data;
- routing rules that turn provider events into calls to the right destination
  service, and turn service requests into provider actions;
- runtime placement, so private account sessions and browser/device state stay
  local while portable webhooks and APIs can run in the cloud.

Adapters are intentionally replaceable. WhatsApp, Telegram, browser spokes,
financial connectors, local scripts, serverless webhooks, and future connectors
should capture provider events or expose provider actions, then pass the request
into Xallet for identity resolution, permission checks, routing, and audit.

## Account Route Model

An account route is the central product primitive. It connects:

- a source provider account or channel;
- an event, data type, or action surface;
- an approved destination service, hook, workload, or provider account;
- a grant that says exactly what fields and actions are allowed;
- a placement rule that says where the route can run;
- an audit record for every delivery, request, approval, and result.

Examples:

- WhatsApp receipt messages -> finance service with attachment metadata only.
- Bank transaction webhook -> personal ledger and notification route.
- Browser page capture -> notes account with selected text and URL.
- Telegram command -> local script runner after one-time approval.
- Service request -> draft message in a social account, requiring user approval
  before send.

## Workload Model

Xallet workloads are implementation units behind provider adapters, route
destinations, or local capabilities. They are described as service manifests in
`@xallet/runtime-core`. The desktop host reads local registry manifests from
`registry/services/*.xallet.json`; the same shape can later be backed by a
remote registry or marketplace.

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
- profile/account linking, grants, and route controls;
- logs, health checks, ports, secrets, and persistent volumes;
- an API bridge that browser extensions and mobile clients can control.

## Browser Extension First

The browser extension host is the lightweight runtime and browser capability surface. It should provide:

- Xallet Hub sidebar for active spokes;
- WebContainer runtime for browser-compatible Node services;
- NodePod runtime for browser-local Node workloads where supported;
- spoke SDK for extension modules to register state and UI with the Hub;
- remote-control path for desktop-only workloads;
- browser account, page context, and automation capabilities that can be routed
  through Xallet.

## Cloud Runtime

Cloud workloads should be used when the action does not require a private local session, device-local file, or active browser context. They are good targets for:

- webhook receivers;
- stateless action handlers;
- durable APIs and background jobs;
- connectors that should stay reachable while the user's desktop is offline.

Cloud services should still treat Xallet as the authority for account context,
authorization, routing decisions, and audit.

## Product Direction

Xallet should feel like a wallet and switchboard for digital life: connect the
accounts an entity owns, define what each service can see or do, route provider
events and service requests through explicit grants, and keep private account
context on the right host by default.
