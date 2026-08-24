# Xallet Use Cases

Xallet starts as a wallet for digital life: an entity-owned gateway for digital
accounts, provider identities, account data, devices, and web services.

The core job is not to run agents or become a generic runtime platform. The core
job is to let a person or organization connect digital accounts once, decide
what can listen or act, and route information or actions between providers and
services without re-syncing the same private context into every tool.

## Product Thesis

An entity should be able to connect WhatsApp, Twitter/X, Telegram, email,
banking, card, payment, browser, storage, local files, scripts, webhooks, and
other provider accounts into Xallet as the owned wallet instance.

From there, the entity controls:

- which services can listen to which account events;
- which adapters can read from or write through which provider accounts;
- which peers can perform provider actions;
- which destinations receive routed account information;
- which actions require approval before running;
- which state stays local and which state can move to a cloud runtime.

The user's chat, command, desktop, browser, or mobile surface is a controller or
Link peer for this wallet. It should let the user inspect connected accounts, approve
actions, change routes, and trigger capabilities. It should not make Xallet an
agent runtime.

## Core Concepts

### Channel

A provider surface where information appears or actions can be taken.

Examples:

- WhatsApp account or group
- Telegram bot, account, chat, or group
- Twitter/X account, timeline, DM, list, or search
- email inbox
- bank account, card account, wallet, or payment provider
- browser tab or profile
- GitHub issue, PR, or notification stream
- calendar, notes, task app, or storage provider

### Provider Account

A connected account or identity at an external provider that Xallet can route
from or route to.

Examples:

- social account, page, group, or DM surface;
- financial account, card, wallet, payment processor, or ledger feed;
- email inbox, storage drive, calendar, or notes account;
- browser profile, extension identity, or site session.

Provider accounts are the primary wallet objects. Xallet should store the
account identity, linked entity/profile, session metadata, route permissions,
and safe account state needed for downstream services.

### Adapter

A replaceable connector that talks to an external system and normalizes events
or actions into Xallet.

Examples:

- WhatsApp headless adapter
- Telegram webhook adapter
- Twitter/X reader or poster adapter
- browser extension spoke
- local file watcher
- webhook receiver
- GitHub connector

Adapters should not own user policy. They capture provider events or expose
provider actions, then ask Xallet to resolve identity, authorization, routing,
and state.

### Node

A runtime, device, or application surface that belongs to an entity and can
perform capabilities for Xallet.

Examples:

- Host Node with a local Main peer and runtime capabilities
- Guest Node with a remote or local Sync peer
- browser extension Link peer
- iOS Link peer
- local script runner
- cloud worker
- local model runtime
- headless browser runtime

Peers expose capabilities, heartbeat presence, receive invocations, and return
results. Node kind names the Computer-level home; peer role defines whether a
participant is `main`, `sync`, or `link`. Capabilities define whether a peer can run the Xallet shell, link
browser/mobile context, supervise workloads, prompt for approval, or store and
forward sync data.

### Host Node

A Host Node's Main peer runs `xalletd`, the Xallet shell/backend runtime.

Examples:

- macOS desktop app with embedded or supervised local `xalletd`;
- Windows desktop app with embedded or supervised local `xalletd`;
- Linux desktop app with embedded or supervised local `xalletd`;
- remote/cloud `xalletd` for webhooks, public APIs, background routes, and sync
  relay.

The Main peer can make decisions about identity, grants, routes, audit, and
sync when it has the right capabilities and grants. Its Host Node is preferred
for private account sessions and local files. Guest Nodes are the remote or
secondary execution homes for durable integrations and reachability.

### Link Peer

A Link peer exposes narrower browser/mobile/provider capabilities without
owning the whole wallet control plane.

Examples:

- Chrome extension;
- Firefox extension;
- Safari extension;
- iOS app.

Link peers can send events, heartbeat state, capability updates, and approval
decisions to Main or Sync peers. They receive approved commands back through
the entity graph.

### Entity Node Graph

An entity can have many Nodes and peers at once:

- one Host Node with its Main peer;
- zero or more Guest Nodes with Sync peers;
- desktop, browser, mobile, and provider Link peers attached through a Node.

Each peer has a stable `node_id`, `entity_id`, `node_kind`, `peer_role`,
`parent_node_id`, placement, capabilities, public key, trust level,
`last_seen`, and `sync_cursor`. Main and Sync peers exchange append-only
control-plane events so Nodes can converge on the entity's account, grant,
route, and audit state.

### Hook

A user-authorized service listener that receives selected Xallet events and may
request actions.

Examples:

- "Forward WhatsApp purchase receipts to my finance workflow."
- "Let my accounting service read card transaction metadata, but not balances."
- "Let this local script listen for Telegram messages from my family group."
- "Let this webhook receive Twitter mentions, but only as read-only events."
- "Let this browser extension listen for selected page-save events."

Hooks are not inherently trusted. A hook needs a grant that says what it can
listen to, which data fields it can see, and which actions it can request.

### Route

A policy-backed rule that maps a provider event, account data request, or
requested action to a destination.

Examples:

- WhatsApp DM from one sender -> local notification + event log
- card transaction event -> ledger service + notification
- Telegram command -> local script runner with approval
- Twitter mention -> webhook destination with redacted payload
- browser page selection -> notes adapter
- GitHub notification -> desktop task list

### Authorization

A user-owned grant that defines what a service, hook, adapter, node, or external
client can do.

Authorizations should be scoped by:

- entity/profile
- provider account
- channel
- sender or group
- event type
- readable fields
- action type
- destination
- runtime placement
- approval requirement
- expiration or revocation state

## Primary Use Cases

### 1. Connect Digital Accounts Into One Wallet

The user connects WhatsApp, Telegram, Twitter/X, email, browser, financial, and
other provider accounts to Xallet. Xallet stores provider links, account
identities, channel metadata, route permissions, session metadata, and normalized
event history.

The user should not need to sync WhatsApp, banking data, browser context, or any
other provider account separately into every app, script, or automation service.
Xallet becomes the wallet that other tools ask for scoped access.

Success looks like:

- connected accounts are visible in the console;
- recent events are inspectable;
- provider identities are linked to Xallet profiles;
- adapters can be replaced without changing downstream routes.

### 2. Route Provider Data To Approved Services

The user defines where information should go after it arrives.

Examples:

- Route selected WhatsApp messages to a local note archive.
- Route card or bank transaction metadata to a personal ledger.
- Route Telegram webhook events to a cloud worker.
- Route Twitter/X mentions from specific people to a notification channel.
- Route browser extension page captures to a local file or remote API.
- Route receipts, links, images, or commands into specialized workloads.

Success looks like:

- routes can be created without editing adapter code;
- each route records source, destination, policy, and delivery status;
- failed delivery is visible and retryable;
- sensitive fields can be withheld or redacted per route.

### 3. Control What Services Can Hear

The user can install or register hooks that listen for Xallet events, but each
hook must be scoped.

Examples:

- A finance hook can read receipt-like messages but not full chat history.
- An accounting service can read transaction categories but not raw credentials.
- A social listening hook can read public Twitter mentions but not DMs.
- A family assistant hook can receive messages from one Telegram group only.
- A webhook can receive event metadata but not attachments.

Success looks like:

- hooks declare the event types and fields they want;
- Xallet shows requested access before approval;
- the user can revoke or pause a hook;
- the audit log shows every delivery to each hook.

### 4. Control What Services Can Do

Some hooks need to request actions, not only listen.

Examples:

- "Post this reply to Twitter/X."
- "Send this message to WhatsApp."
- "Pay this invoice from this account."
- "Create a virtual card for this purchase."
- "Open this URL in my desktop browser."
- "Run this local script."
- "Create a GitHub issue."
- "Save this artifact to local storage."

Success looks like:

- high-risk actions require explicit approval;
- grants distinguish read, draft, send, pay, invoke, and admin-like actions;
- local-only capabilities cannot be silently moved to cloud runtimes;
- every action stores who requested it, what approved it, and where it ran.

### 5. Chat With Xallet As A Control Surface

The user can chat with Xallet or use command-like prompts to operate the wallet.

This is not an agent requirement. The chat surface should be a controller over
Xallet state and actions.

Examples:

- "Show me what services can read my WhatsApp messages."
- "Show me what can receive transaction data from my card account."
- "Pause the Twitter route until tomorrow."
- "Approve this Telegram action once."
- "Send this browser capture to my notes workflow."
- "What changed in my connected accounts today?"
- "Revoke the webhook that can post to Twitter."

Success looks like:

- chat commands map to explicit gateway APIs;
- dangerous commands return approval prompts;
- the UI shows the same pending approvals and audit records as chat;
- external agents can use the same APIs but do not become part of Xallet core.

### 6. Keep Private Context Local By Default

Some sources and actions require local placement.

Examples:

- browser cookies and active browser tabs;
- WhatsApp local session state;
- files on the user's machine;
- local scripts;
- private model runtimes;
- device location or camera capabilities.

Success looks like:

- manifests declare local, device, remote, or cloud runner targets;
- routes fail closed when a destination asks for data it cannot receive;
- local nodes expose capabilities without leaking raw local state by default;
- cloud hooks get only the fields explicitly allowed.

### 7. Manage Cookie And Privacy Preferences From The Browser Extension

The browser extension should let the user manage cookie consent and privacy
preferences across sites from Xallet, similar in spirit to dedicated
cookie-consent tools such as Super Agent.

The goal is not just to click banners. The goal is to give the user a durable,
inspectable preference package that can be applied consistently across browser
profiles, sites, and connected workflows.

Examples:

- "Reject non-essential cookies on every site by default."
- "Allow analytics cookies only on these domains."
- "Always open the cookie settings panel instead of accepting a banner."
- "Remember my consent choice for this site and sync it to my other browser
  profile."
- "Show me which sites ignored or changed my previous preference."
- "Let this hook know that a site requested marketing consent, but do not expose
  my session cookies."

Success looks like:

- the extension detects consent banners and known consent-management platforms;
- Xallet stores site-level and category-level consent preferences;
- rules can be global, profile-specific, domain-specific, or temporary;
- the user can inspect what was accepted, rejected, clicked, or blocked;
- preference changes are auditable and reversible;
- cookie/session data stays browser-local unless the user grants narrow access;
- hooks can observe consent events without receiving raw cookies by default.

This use case needs a stronger permission boundary than ordinary page events.
Cookie preferences, consent state, and session cookies are separate things:

- preference policy can be stored in Xallet;
- consent events can be routed to hooks;
- cookie metadata can be inspected with explicit permission;
- raw session cookies should be treated as high-risk secrets and kept out of
  hooks unless the user grants a narrow, temporary, auditable exception.

### 8. Use External Services And Agents Without Becoming One

An external service, agent, model runtime, or app can ask Xallet for account
information or provider actions through scoped APIs.

Examples:

- a coding agent asks to open a browser URL through a node;
- a model runtime asks to draft a WhatsApp reply;
- an accounting app asks for receipt and transaction metadata;
- a task app asks for selected Telegram events;
- a cloud workflow asks Xallet to invoke a local script when the desktop is
  online.

Success looks like:

- agents are clients, not the product core;
- Xallet grants them scoped access;
- Xallet records their requests and results;
- the same policy path applies to humans, hooks, agents, and apps.

## First Product Goal

The first goal is to run a personal Xallet instance and let it receive data from
at least one connected provider account.

At this stage, Xallet does not need to execute actions. It needs to prove that a
user can start the wallet, connect an adapter, receive provider events,
normalize them, store them, and inspect them from the console.

Success looks like:

1. A local Xallet instance starts with a stable gateway API and health endpoint.
2. The desktop console can see the running instance.
3. One provider adapter, such as Telegram, WhatsApp, Twitter/X, email, or a
   financial feed, can be connected.
4. Incoming messages, mentions, transactions, receipts, or events arrive in
   Xallet.
5. Xallet records the provider account, channel, sender, event type, timestamp,
   and safe payload fields.
6. The user can inspect received events in the desktop console.
7. The same event shape can support additional provider accounts without
   rewriting the gateway core.

The practical first slice is therefore:

1. `xalletd` running locally.
2. one provider adapter registered from the service registry;
3. one provider account linked or configured;
4. one inbound event endpoint or adapter bridge;
5. one normalized `events` store;
6. one console view for connected adapters and received events.

## Second Product Slice

After the instance can receive data, the next slice should prove the full
gateway loop:

1. Register one node, such as the desktop daemon or browser extension.
2. Register one hook that listens to a narrow event type.
3. Route one event from the channel into the hook.
4. Let the hook request one action through a node.
5. Ask the user for approval before the action runs.
6. Store the event, grant, approval, invocation, result, and audit entry.
7. Show the whole flow in the desktop console.

## First Build Surface

These use cases need a small set of durable wallet resources before they need
more adapters:

- `entities`: people, organizations, or groups that own connected accounts.
- `profiles`: the entity's personal, brand, or organization identities and
  aliases.
- `provider_accounts`: connected WhatsApp, Telegram, Twitter/X, browser, or
  financial/service accounts.
- `adapters`: registered connectors that ingest events or expose provider
  actions.
- `nodes`: runtimes or devices that can execute capabilities.
- `capabilities`: named actions a node or adapter can perform.
- `hooks`: user-approved listeners for selected event streams.
- `routes`: policy-backed event-to-destination rules.
- `grants`: scoped permissions for hooks, clients, adapters, and nodes.
- `preference_policies`: user rules for browser privacy, consent, cookies, and
  per-site behavior.
- `approvals`: pending and completed user decisions for sensitive actions.
- `events`: normalized inbound facts from adapters and nodes.
- `invocations`: requested actions, execution placement, results, and failures.
- `audit_entries`: append-only records of delivery, approval, and execution.

The first implementation can keep this local and simple. The important part is
that adapters, hooks, and external clients all pass through the same Xallet-owned
identity, routing, authorization, and audit path.

## Non-Goals

- Xallet does not need to own agent personas, agent memory, or agent sessions.
- Xallet should not make adapters responsible for user authorization policy.
- Xallet should not require every integration to ingest raw private history.
- Xallet should not expose broad account/session access when narrow event grants
  would work.
- Xallet should not treat cloud runtimes as equivalent to local runtimes for
  private account sessions, browser context, files, or device state.

## Design Pressure

Every feature should answer these questions:

- What account, profile, or channel is involved?
- What adapter produced the event or action surface?
- What hook, client, or user is asking to listen or act?
- What exact data fields are allowed?
- What runtime or node will execute the action?
- Does the action require approval?
- What audit record proves what happened?
