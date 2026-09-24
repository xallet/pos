# Xallet Product Model

> **Xallet is a wallet for your digital life.**
>
> Just like a crypto wallet holds your keys and lets you interact with blockchains,
> Xallet holds your digital identities and lets you interact with all your online
> services — from a single control center, on any device.

---

## The Big Idea

Today your digital life is scattered:

- Your **Telegram** lives in your phone
- Your **WhatsApp** lives in another app
- Your **browser profiles** live in Chrome/Arc/Brave
- Your **storage** lives in Google Drive / Dropbox
- Your **automation** lives in scripts and browser extensions
- Your **AI tools** live in Ollama / OpenAI / Anthropic
- Your **dev environments** live in Docker containers

None of these know about each other. You manage them separately. You have different
profiles, different sessions, different permissions for each.

**Xallet unifies them.** It gives you one place to manage access and one control
plane for your digital services — locally when privacy matters and remotely
when durable availability matters.

---

## Profile, Entity, and Identity

These three concepts are deliberately separate:

- A **Profile** is the human-facing subject: a person, household, team, or
  persona whose digital life Xallet monitors.
- An **Entity** is the durable boundary behind that Profile. It owns the peer
  network, Connections, Pockets, Loads, Permissions, and Activity.
- An **Identity** is a managing principal: a person, recovery principal, or
  delegate allowed to manage a Profile. It is not a browser account and it is
  not a peer signing key.

They are also optional for local monitoring. A fresh Xallet begins in
**Observe mode**: it creates only a stable local peer identity and a
privacy-safe observation of this Computer. It does not invent an Entity,
Profile, managing Identity, or Node membership.

Establishing ownership changes Xallet to **Control mode**. The new Entity
claims the same local Computer ID and its existing Activity; it does not create
a second Computer. Control mode enables Pockets, Permissions, pairing,
routing, synchronization, and remote access.

Security follows the same boundary:

- The **Entity** has a recovery seed: a 24-word phrase that deterministically
  recreates its authority. A user backs it up when Xallet generates it, or
  supplies one they already own to restore the same Entity. An optional recovery
  passphrase is never stored by Xallet.
- An **Identity** has passkeys. Their private material stays in the user's
  authenticator; Xallet stores and verifies only the WebAuthn credential record.

When the user chooses to establish ownership, they create a Profile. Xallet generates a recovery phrase,
asks the user to back it up, derives the backing Entity and first managing
Identity, and immediately attaches the local Main peer through a Computer
inventory claim and refresh. The client then enrolls a passkey for the owner Identity.
Read [Xallet Seed v1](xallet-seed.md) for the recovery and derivation contract.

### Software on a Computer

Every software unit observed by Xallet is a **Package**. Packages are
categorized by role: **Organizers** coordinate the environment (shells,
webviews, displays, virtualizers); **Managers** install or control software
(browsers, installers, package managers, container managers); **Builders**
provide runtimes and engines; and **Workers** perform user, business,
automation, or service work.

A **Pack** is an active runtime unit. A Worker Pack is a running instance of a
Worker Package. A Container Pack is an optional isolation boundary created by
a Manager and may contain Worker Packs. Reusable execution capabilities belong
to Builder Packages; the package model is defined in
[Software Package Model](software-package-model.md).

The other side of a Computer is its **Packets**: non-software units available
to work. A Packet is a **Volume**, **Network**, or **Peripheral**. Packages and
Packs can use Packets, while trusted Organizer Packages observe or control
them. Packet is the product name for this branch; CPU/memory limits and
provider-native objects keep their narrower implementation terminology.

### What you can do with it

- Create or update a Profile (name and display name)
- Add a recovery or delegated managing Identity later
- See which Main peer coordinates the Entity
- Use the Entity as the durable root for Connections and Permissions

---

## Your Accounts: Account Links

An **Account Link** is a connection from your Profile's Entity to a real-world account
on some service.

| You have... | Xallet calls it... | Example |
|-------------|-------------------|---------|
| Your Telegram account | Account Link (telegram) | `provider=telegram`, `providerAccountId=+123456` |
| Your WhatsApp account | Account Link (whatsapp) | `provider=whatsapp`, session-backed |
| Your Google account | Account Link (google) | OAuth-linked identity |
| Your GitHub account | Account Link (github) | Used for code + automation |
| Your AWS account | Account Link (aws) | Cloud provider access |

Each Account Link has:

- **Status** — `pending` (not yet authorized), `active` (linked and working), `disabled`
- **Metadata** — provider-specific extras (phone numbers, emails, scopes)
- **Label** — your human-readable name (e.g. "Personal Telegram", "Work WhatsApp")

### What you can do with it

- Link a new account (OAuth, QR login, phone number, etc. — depends on the adapter)
- Rename, enable, or disable a linked account
- See all linked accounts in one place
- Unlink an account (revoke access)

---

## Where Accounts Live: Account Bindings

An **Account Binding** says *"this account is available on this device"*.

You might link your Telegram account once, but use it from three places:

| Device | Binding Status | Priority |
|--------|---------------|----------|
| Your Mac (desktop app) | online | 1 (highest) |
| Your browser extension | online | 2 |
| Your iPhone (iOS app) | offline | 3 (fallback) |

Xallet routes events to the **best available binding** — highest priority, online,
and capable of the requested action.

Each binding also records:

- **Capabilities** — what this binding can do (e.g. `telegram.send`, `browser.cdp`)
- **SessionRef** — the active session identifier (e.g. a WhatsApp session string)
- **LastSeen** — when this binding was last active

### What you can do with it

- See which devices have access to which accounts
- Prioritize devices ("prefer desktop over browser")
- Disable a binding without unlinking the account

---

## What Accounts Can Do: Grants

A **Grant** is a permission. It answers: *"what is this account allowed to do?"*

Grants are attached to an Account Link and specify:

| Field | Meaning | Example |
|-------|---------|---------|
| `eventTypes` | Which kinds of events are allowed | `["message", "reaction"]` |
| `allowedFields` | Which fields in the event payload are visible | `["text", "senderId"]` |
| `approval` | Whether the user must approve each use | `automatic` or `every-time` |

Grants let you say things like:

- *"My Telegram bot can read messages, but only the text — not my contacts list."*
- *"My WhatsApp account can send messages, but only after I approve each one."*

### What you can do with it

- Create grants when linking an account (the adapter tells you what it needs)
- Review and update grants later
- Revoke a grant (immediately removes that capability)

---

## Where Events Go: Routes

A **Route** is a rule that says *"events from this account, of this type, go to this
capability on this node."*

Example routes:

| Source | Event | Grant | Target |
|--------|-------|-------|--------|
| Telegram (personal) | `message` | G1 | `telegram.send` → desktop |
| WhatsApp (work) | `message` | G2 | `browser.cdp` → browser extension |
| GitHub | `push` | G3 | `webhook.deliver` → cloud runtime |

Routes are the **wiring diagram** of your digital life. They are how Xallet knows
that when a Telegram message arrives, it should be delivered to your desktop app’s
Telegram adapter — not your phone.

### What you can do with it

- View active routes (usually managed by the system or adapter configuration)
- Enable/disable routes
- Set preferred nodes for specific capabilities

---

## The Delivery Pipeline

When an event arrives (e.g. a new Telegram message), here is what happens:

```
Provider sends event
  │
  ▼
Adapter (Telegram client running in xallet)
  │
  ▼
POST /api/events
  │
  ▼
Control Plane
  │
  ├─► Look up AccountLink (which xallet account is this?)
  ├─► Check Grant (is this event type allowed?)
  ├─► Look up Route (where should it go?)
  │
  ▼
Delivery created (status: pending_approval / queued)
  │
  ▼
Delivery worker (background)
  │
  ├─► Select best endpoint (by capability, placement, trust)
  ├─► Send HTTP request to target node/capability
  ├─► Record result
  │
  ▼
Status: delivered | retry_wait | failed | rejected
```n
Key behaviors:

- **Idempotent** — each delivery has a unique key; duplicates are ignored
- **Retry with backoff** — failed deliveries retry automatically
- **Approval gated** — some deliveries require explicit user approval before sending
- **Audited** — every delivery attempt is logged

### What you can do with it

- View delivery history (what was sent, where, when)
- Approve or reject pending deliveries
- Retry failed deliveries manually

---

## Your Devices: Nodes and Peers

Xallet runs across Computer-level **Nodes** and the separately identified
**Peers** attached to them.

| Computer / peer | Topology | Placement | What it does |
|------|------|-----------|---------------|
| MacBook / `xalletd` | Host Node / Main peer | `device` | Runs containers, processes, VMs; primary control |
| MacBook / Desktop | Link peer on the Host Node | `device` | Gateway console and approval surface |
| Chrome extension | Link peer | `device` | Browser automation, spoke adapters |
| iPhone (iOS app) | Link peer | `device` | Share, keyboard, and browser capabilities |
| Cloud server / `xalletd` | Guest Node / Sync peer | `remote` | Always-on workloads, webhooks, and synchronization |

### Node pairing

New Nodes and peers must be **paired** with your entity. Pairing uses one-time
claim tokens and Ed25519 signatures, so only devices you authorize can join your entity.

### What you can do with it

- See all paired nodes
- View node status, capabilities, last seen
- Revoke a node (unpair a lost or compromised device)

---

## What Runs: Pockets, Loads, and Packs

A **Pocket** declares a desired goal. Its **Loads** are scheduled runtime
responsibilities, and the active units observed on Computers are **Packs**.
Registry service manifests define reusable execution behavior; they are
implementation inputs rather than another product object.

### Pack placements

| Category | Driver | What it runs | Where it runs |
|----------|--------|-------------|---------------|
| **Container Packs** | `oci` | Browserless, Ollama, databases, any OCI image | Desktop (Docker/Podman) or cloud |
| **Dev environments** | `devcontainer` | Standard `devcontainer.json` projects | Desktop (Docker/Podman) |
| **Processes** | `process` | Native binaries, scripts, Node.js servers | Local OS |
| **VMs** | `virtual-machine` | Full virtual machines (macOS, Linux, Windows) | Local (VZ/QEMU) or cloud |
| **Browser automation** | `extension-spoke` | Browser extension spokes | Chrome/Firefox/Arc |
| **Cloud targets** | `remote-control` / `deploy-command` | Cloud Run, ECS, Lambda, Workers | Cloud providers |
| **In-browser** | `webcontainer` / `nodepod` | StackBlitz-style runtimes | Browser |

### Load lifecycle

Each workload has a desired state (`stopped` / `running`) and an observed state
managed by the Supervisor:

```
User clicks Start
  │
  ▼
Supervisor
  │
  ├─► Run pre-start lifecycle hooks (initializeCommand)
  ├─► Resolve the workload spec (image, env, volumes, ports, features)
  ├─► Pull/build the container image (if OCI/devcontainer)
  ├─► Create + start the container / process / VM
  ├─► Health probe until healthy
  └─► Publish endpoints to the control plane
```

When the user clicks Stop (or the workload crashes and exceeds restart limits):

```
Supervisor
  │
  ├─► Run post-stop lifecycle hooks (shutdownCommand)
  ├─► Stop the container / process / VM
  ├─► Remove residual containers
  └─► Unpublish endpoints
```

### What you can do with workloads

- Start / stop / restart workloads from the desktop console or API
- View logs and health status
- Configure secrets, ports, volumes, and environment per workload
- Scale replicas (for multi-service applications)
- Attach disks (persistent storage for stateful workloads)

---

## Putting It Together: A Day With Xallet

Here is how the pieces connect in practice.

### Scenario: You are a developer working on a project

1. **Profile** — you create your Profile on first launch. Xallet creates the
   backing Entity and attaches your first managing Identity.

2. **Peers** — the MacBook runs the Main peer; the desktop app and browser
   extension join as Link peers in the Entity network.

3. **Account Links** — you link your GitHub account and your Telegram account.

4. **Grants** — your GitHub link gets a grant that allows `push` events only.

5. **Routes** — GitHub push events are routed to a `webhook.deliver` capability on
   your MacBook. Telegram messages are routed to the Telegram adapter on your desktop.

6. **Bindings** — your GitHub link is bound to your MacBook with high priority. Your
   Telegram link is bound to both MacBook and browser extension.

7. **Workloads** — you start the following workloads from the Xallet console:
   - **Browserless** (`oci`) — a managed Chrome container for scraping/automation
   - **Ollama** (`oci`) — local LLM runtime
   - **My dev environment** (`devcontainer`) — your project’s `devcontainer.json`
     with git, node, and python features resolved and installed
   - **Telegram webhook bot** (`process`) — a Node.js script that forwards messages

8. **Event flow** — a GitHub push arrives:
   - GitHub adapter → Control Plane → Grant check → Route match → Delivery to
     MacBook webhook endpoint → your bot receives it → sends you a Telegram message

9. **Multi-device** — you close your laptop, open your browser, and continue via the
   extension. The Telegram binding on the extension becomes active. Browserless
   continues running on your Mac through the Host Node's Main peer.

---

## What Xallet Gives You That Nothing Else Does

| Benefit | How |
|---------|-----|
| **One managed digital life** | Profile + Entity + trusted peer network |
| **One place for all accounts** | Account links + bindings |
| **Fine-grained permissions** | Grants with field-level access control |
| **Smart event routing** | Routes + delivery worker with retry and approval |
| **Portable workloads** | Same manifest runs on Docker, Podman, Apple Container, VZ, QEMU, cloud |
| **Standard dev environments** | devcontainer.json support with OCI feature marketplace |
| **Multi-device without re-auth** | Session refs + binding priority + sync |
| **Audit everything** | Full control plane audit trail |
| **Quarantine, not block** | Suspicious events are isolated for review, not silently dropped |
| **No cloud lock-in** | Local-first, optional cloud, no mandatory backend |

---

## Glossary (Product Terms → Code Terms)

| You say... | Code says... |
|------------|-------------|
| "Me" / "My identity" | `Entity` |
| "Linked account" | `AccountLink` |
| "This account on this device" | `AccountBinding` |
| "Permission" | `Grant` |
| "Rule" / "Pipeline" | `Route` |
| "Message / event sent" | `Delivery` |
| "Normalized event" | `CanonicalEvent` |
| "Device" | `Node` |
| "Pair / trust a device" | `PairingToken` + `NodeRecord` |
| "App / tool / service" | `Workload` |
| "Container / Docker image" | OCI `Driver` |
| "Dev environment" | `devcontainer` `Driver` |
| "Script / binary" | `process` `Driver` |
| "Virtual machine" | `virtual-machine` `Driver` |
| "Cloud function / Worker" | `deploy-command` / `remote-control` `Driver` |
| "Desired config" | `Manifest` |
| "Actual status" | `State` |
| "Control center" | `xalletd` (backend) + desktop console (frontend) |
| "Event log" | `AuditEntry` |
| "Suspicious event" | `QuarantinedEvent` |
| "Local-first state" | `Store` (in-memory + fs/sqlite) |
| "Identity/routing database" | `ControlPlane` (SQLite `control.db`) |

---

*This document describes the product model as implemented in the xallet backend.
For the internal architecture, see [xallet-backend-architecture.md].*

---

## Xallet Is a Personal Kubernetes

Xallet follows the same declarative, control-loop pattern as Kubernetes, but scoped
to a single person's digital life instead of a cluster of machines.

| Kubernetes | Xallet |
|------------|--------|
| **Cluster** | **Entity** — your identity graph |
| **Node** | **Node** — a paired device or host (desktop, browser, cloud) |
| **Pod** | **Workload** — a running process, container, or VM |
| **Service** | **Capability** — a named endpoint a workload exposes (`telegram.send`, `browser.cdp`) |
| **Deployment / Manifest** | **Manifest** (`*.xallet.yaml`) — desired state declared in YAML |
| **Controller / Reconcile loop** | **Supervisor** — continuously drives observed → desired state |
| **Ingress** | **Route** — rules that direct events to capabilities on nodes |
| **ConfigMap / Secret** | **Secrets + environment** — injected at runtime |
| **PersistentVolume** | **Disk / Volume** — named storage attached to workloads |
| **ServiceAccount / RBAC** | **Grant** — permissions with field-level ACL and approval policy |
| **Endpoint** | **NodeEndpoint** — a URL + capability binding on a specific node |
| **Namespace** | **Entity scope** — all control plane data is scoped to one entity |
| **Label selector** | **Capability + placement** — route workloads and events by capability and node placement |

### What this means in practice

Just as Kubernetes lets you say *"I want 3 replicas of nginx"* and the system
makes it happen, Xallet lets you say *"I want Telegram running on my desktop"* and
the supervisor starts it, health-checks it, restarts it if it crashes, and routes
messages to it.

The key difference: Kubernetes schedules containers on a cluster. Xallet schedules
**services for an identity across nodes**. The unit of scheduling is not *"a container"* —
it is *"a capability for an account binding"*. A Telegram workload is scheduled
on your desktop because that is where your Telegram account binding is online and
highest-priority.

### What you get from this model

- **Declarative** — describe what you want; xallet makes it so
- **Self-healing** — crashed workloads restart, failed deliveries retry, orphaned resources are cleaned up
- **Multi-node** — the same identity and workloads span your laptop, browser, phone, and cloud
- **Portable** — a manifest runs on Docker, Podman, Apple Container, VZ, QEMU, or cloud without changes
- **Secure by default** — grants, approvals, audit log, quarantine, and ed25519 node pairing
