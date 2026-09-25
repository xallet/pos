# Xallet

**Xallet** is a wallet for digital life: a control and command center for
digital accounts, provider identities, account data, and user-authorized
actions.

Xallet is delivered as library-first software. The Kernel, protocols,
transports, Package SDKs, client SDKs, and extension contracts are the reusable
product. `xalletd` and `xallet` are reference headless distributions assembled
from those parts; applications may compose the same libraries without becoming
forks of a single official app.

The product distribution goal is **application libraries and composable
binaries**. Libraries embed Xallet into applications and services. Binaries run
Nodes, clients, Interfaces, and Packages as independent processes over the same
versioned contracts. Neither path requires a single first-party application.

The goal is to let an entity connect social accounts, financial accounts,
browser profiles, storage accounts, and other provider accounts once, then use
Xallet as the route point between those providers and any approved service that
wants to send or receive data on the entity's behalf.

Xallet is built as a multi-node wallet. Roles describe composable operating modes,
placement says where the node lives, and capabilities say what it can do:

- **Host nodes:** desktop or cloud runtimes that execute workloads and routes.
- **Link nodes:** browser extensions, mobile apps, and provider surfaces.
- **Sync nodes:** remote or device store-and-forward replicas; a host may also be a sync node.
- **Placement:** `device` for user devices, `remote` for cloud/server/provider
  placements.
- **Capabilities:** behavior markers such as `core.runtime`,
  `workload.supervision`, `browser.context`, `browser.index`,
  `approval.prompt`, and `sync.storeForward`.
- **Features:** domain/product behavior built on top of capabilities, such as
  policy indexing or privacy monitoring.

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
- entity node membership, so device nodes and remote nodes can know they belong
  to the same entity and sync through explicit cursors, grants, and route
  policies.

Adapters are intentionally replaceable. WhatsApp, Telegram, browser spokes,
financial connectors, local scripts, serverless webhooks, and future connectors
should capture provider events or expose provider actions, then pass the request
into Xallet for identity resolution, permission checks, routing, and audit.
Adapter observations retain their own payload CIDs while Xallet reconciles them
through a semantic content ID, so different runtimes and implementations can
observe one logical provider event without executing its routes twice.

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
`@xallet/runtime-core`. `xalletd` reads local registry manifests through its
registry sources; development uses
`infra/registry/services/*.xallet.yaml`, while packaged and deployed hosts can
use a bundle or remote registry without changing the manifest shape.

Each manifest declares:

- the workload identity, category, capabilities, secrets, ports, and health checks;
- which runners/targets can run it;
- the driver each target should use, such as managed OCI, local process, WebContainer, NodePod, Cloudflare Workers, Vercel, or remote control.

For OCI workloads, Xallet is the cluster control plane. The CLI or an optional
Link client changes desired state; it does not run container commands.
`xalletd` schedules each service onto an eligible local engine and continuously
reconciles desired state against inspected container state.

Initial workloads include:

- WhatsApp Headless
- Telegram Headless
- Browser Route Handler Starter
- Telegram Webhook Adapter
- Browser Use
- Local Script Runner
- Local Model Runtimes

See [doc/plans/federated-compose.md](doc/plans/federated-compose.md) for the
proposed multi-engine placement plan that places OCI services across Docker,
Podman, and Apple Container while keeping lifecycle and cross-engine endpoints
under `xalletd`.

## Library-First Delivery

The reusable libraries own the Xallet model and security boundaries. The
repository's reference local distribution assembles them as an independently
installed `xalletd` service and the `xallet` CLI. The operating system
supervises the daemon; clients attach through authenticated interfaces and
cannot bundle, launch, or own it. The reference distribution demonstrates:

- service catalog and desired-state controls;
- direct managed OCI orchestration across Docker, Podman, and Apple Container;
- provider deploy targets such as Cloudflare Workers and Vercel for serverless webhook services;
- local process supervision;
- account session management for WhatsApp, Telegram, and similar services;
- profile/account linking, grants, and route controls;
- logs, health checks, ports, secrets, and persistent volumes;
- authenticated interfaces that browser extensions, mobile clients, and other
  independently built Link peers can use.

Xallet does not ship an official desktop application. Native applications may
embed the appropriate Xallet libraries or consume the public SDK and `/v1`
contract as Link peers without changing the independently installed runtime
lifecycle.

## Link Nodes

Browser extensions and the iOS app are device `link` nodes. They should expose
constrained capabilities rather than becoming the durable authority for
identity, grants, routes, or audit.

Browser extension link nodes should provide:

- Xallet Hub sidebar for active spokes;
- WebContainer runtime for browser-compatible Node services;
- NodePod runtime for browser-local Node workloads where supported;
- spoke SDK for extension modules to register state and UI with the Hub;
- remote-control path for desktop-only workloads;
- browser account, page context, and automation capabilities that can be routed
  through Xallet.

iOS device link nodes should provide share-sheet actions, Safari extension surfaces,
approval prompts, notification interactions, device presence, and mobile-native
capabilities where the user grants them.

## Remote Runtime And Sync Nodes

Remote `host` or `sync` nodes should be used when the action does not require a private local session, device-local file, or active browser context. They are good targets for:

- webhook receivers;
- stateless action handlers;
- durable APIs and background jobs;
- connectors that should stay reachable while the user's desktop is offline.

Remote host and sync nodes should still treat Xallet as the authority for account context,
authorization, routing decisions, audit, and node sync policy.

## Node Sync

All nodes should know themselves as members of an entity graph. Device nodes and
remote nodes can run at the same time and sync through append-only control-plane
events with per-node cursors. Link nodes contribute browser/mobile capability
events; sync nodes can store and forward sealed envelopes until a target node is
online.

See [doc/node-runtime-architecture.md](doc/node-runtime-architecture.md) for
the node role and placement model.

## Product Direction

Xallet should feel like a wallet and switchboard for digital life: connect the
accounts an entity owns, define what each service can see or do, route provider
events and service requests through explicit grants, and keep private account
context on the right host by default.
