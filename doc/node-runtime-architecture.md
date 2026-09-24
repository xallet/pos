# Xallet Node Runtime Architecture

Xallet runs as one Entity graph made of **Nodes** and their **Peers**. A Node
is a Computer-level home; its Peers are the separately identified runtimes and
client boundaries attached to it.

- A **Host Node** has an `xalletd` **Main peer**. It is the Entity's primary
  local control-plane authority.
- A **Guest Node** has an `xalletd` **Sync peer**. It synchronizes with its
  parent Node and may safely offer its local capabilities for authorized work.
- A **Link peer** is a client boundary such as Xallet Desktop, a browser
  extension, or a mobile app. It can be attached through a Host or Guest Node
  even when it runs on another physical device.

`xalletd` is the Xallet shell/runtime capability. The topology is expressed
through Node aggregates and their peer records. The backend persists stable
peer identities for routing, replication, and signatures, then exposes one
Node with a `peers` collection to clients. A Link's `parentNodeId` selects the
Node it joins; it does not create a second Node. The old flat `role`/`roles`
model is not accepted or persisted.

`GET /api/nodes` and `GET /api/nodes/{nodeId}` return this Node-first shape.
The peer registration path remains an internal provider/peer boundary; it is
not the model that desktop, browser, or mobile clients present to a person.

A virtualized guest is a child Computer with its own host-node executor; it is
not a browser/mobile link node. The parent Computer owns guest lifecycle and
delegated execution through its virtualizer Organizer. See
[Guest Computer Execution](guest-computer-execution.md) for the enforced
binding, enrollment, and command-delivery protocol.

## Profile, Entity, and Identity

A **Profile** is the person-facing subject whose digital life Xallet monitors.
Its backing **Entity** owns the peer network, Connections, Pockets, Loads,
Permissions, and Activity. A managing **Identity** is a person, recovery
principal, or delegate permitted to manage that Profile. Neither is a peer:
peer signing keys stay local to Main, Sync, and Link peers.

The initial setup creates a Profile, its backing Entity, and an owner Identity
together. A 24-word recovery seed deterministically owns the Entity; Xallet
shows it once for offline backup and never stores it. Its optional recovery
passphrase is also never stored. The owner Identity then enrolls a passkey whose
private material stays in the user's authenticator. Further Identities can be
attached as managers without transferring the Entity or changing its peers.

The seed-derived Entity authority also signs a public certificate for the
initial Main peer. Xallet verifies that certificate before registering the
local Computer as trusted. The peer retains its own OS-protected signing key;
the recovery seed is not retained as a runtime credential. Restoring on a new
Computer derives the same Entity and issues a new coordinator certificate for
that Computer's existing local peer key.

## Node and Peer Model

Placement describes where the peer's capability actually lives:

- **device:** a node running on a user's device, including desktop apps, browser
  extensions, and mobile apps.
- **remote:** a node running outside the user's device, including a sync
  provider, webhook worker, or server runtime.

Peer roles describe how it participates:

- **Main peer:** the `xalletd` process anchoring a Host Node.
- **Sync peer:** the `xalletd` process anchoring a Guest Node. It syncs with
  its parent and is the gateway for Links attached through that Guest.
- **Link peer:** a user-facing or provider-facing client boundary. Its
  `parentNodeId` names the Xallet Node through which it routes; its
  `placement` and `platform` describe where it actually executes.

Runtime authority follows the peer topology:

- **Main peer:** runs workloads and route execution for its Host Node. Expected
  capabilities include `core.runtime`, `workload.supervision`, `local.secrets`,
  `approval.authority`, `route.execution`.
- **Link peer:** exposes browser, mobile, or provider context without acting as
  the durable runtime. Expected capabilities include `browser.context`,
  `browser.tabs`, `browser.scripting`, `browser.index`, `link.outbox`,
  `mobile.shareSheet`, `approval.prompt`.
- **Sync peer:** stores, forwards, and retries delivery between nodes. Expected
  capabilities include `sync.storeForward`, `sync.presenceWatch`,
  `sync.deliveryRetry`.

Capabilities should stay primitive and grantable. Domain behavior built on top
of those primitives belongs in service metadata such as `features`, not in node
capabilities. For example, a policy-index service can advertise
`features=["policy.index", "site.policy-discovery"]` while relying on
`capabilities=["browser.history", "browser.index"]`.

## Computer Inventory

Identity, topology, declared capabilities, and observed environment are distinct:

- a **peer record** identifies an entity member, its Node attachment, peer
  role, trust, and declared capabilities;
- a **Computer** reports privacy-safe facts observed from its host node at
  a point in time; and
- an **effective capability** is usable only when the environment currently
  supports it and entity policy/grants allow it.

Host nodes publish `xallet.computer.v1` as part of their durable,
replicated runtime inventory. The observation includes operating system,
architecture, Go runtime, CPU count, containerized state, a redacted network
shape, and observed Packages. Chrome, Docker, Podman, and Homebrew are Manager
Packages, while a virtualizer is an Organizer Package. Browser and container
controls have the Manager role. The Computer also carries safe relationships, installation
evidence, Container and Worker Packs, and executable Builder Package observations.

A **Builder Package** is a usable execution surface. Xallet observes
interpreters and toolchains such as PHP, Python, Perl, Node.js, Java, Go, GCC,
Clang, and Rust with portable `runtime.*` and `build.*` capabilities. It
records no executable paths. An installer Manager Package may provide
installation evidence only when Xallet also probes the corresponding Builder
Package successfully.

Pockets can declare portable executable requirements without naming a local
binary:

```yaml
uses:
  packages:
    - runtime.python>=3.12
    - build.go>=1.24
```

Xallet resolves these against the selected Computer. A desired-running Item is
`blocked` when a required Package is missing or incompatible, rather than
starting an incorrect runtime.

An Item can ask the built-in Package Installer Organizer to prepare missing
Packages. The Organizer produces durable Organizer Item State, not a Load. It first
looks for a trusted registry service that provides the requested Package. When
an existing Installer Manager can provision it, the service uses a
`package-install` runner and reuses that Manager's typed installer protocol.
The service can declare a stable package ID or a portable Builder capability;
the latter lets the selected Manager resolve native package IDs for macOS,
Linux, WSL, or Windows. If the package needs custom preparation, the service
may use a `scripted-load` runner with distinct bash or PowerShell steps.
The Organizer is approval-gated by default; after approval it runs
the selected service plan, refreshes the Computer inventory, and verifies the
declared binary before it reports `running`.

```yaml
items:
  - id: computer-packages
    kind: organizer
    source: xallet.package-installer
    desiredStatus: running
    configuration:
      install:
        - runtime.python>=3.12

  - id: importer
    kind: package
    source: xallet.local-importer
    organizer: computer-packages
    desiredStatus: running
    uses:
      packages:
        - runtime.python>=3.12
```

Registry services use a `binary` name for post-install verification and never
persist an absolute executable path. A custom service can therefore provide a
custom Package without changing Xallet source code:

```yaml
id: xallet.host.acme-cli
name: Acme CLI Host Package
version: 1.0.0
publisher: acme
summary: Installs Acme CLI on supported Computers.
capabilities: [runtime.acme-cli]
runners:
  desktop:
    driver: scripted-load
    implementation: xallet.io/script-runner
    binary: acme
    run:
      darwin:  { shell: bash, script: "brew install acme-cli" }
      linux:   { shell: bash, script: "curl -fsSL https://acme.example/install | sh" }
      windows: { shell: powershell, script: "winget install Acme.CLI" }
```

If no suitable service (or fallback installer Manager and trusted recipe)
exists, the Organizer is `blocked`; it never guesses a command. Stopping
this Organizer does not uninstall a shared Computer Package.

The inventory deliberately does **not** contain host names, network addresses,
MAC addresses, browser profiles, cookies, tokens, or account sessions. Browser
installation does not imply that an extension is connected or automation is
granted: those remain explicit link capabilities and account bindings.

A paired Link Package can publish a `LINK_CONTEXT_AVAILABLE` control event to
its host. Xallet materializes that event as a `linkContexts` attachment under
the matching observed Package, with Computer node ID, Package ID, Link-node
ID, an observed subset of that Link's declared capabilities, and an
observation time. A browser extension is one possible Link Package; it sends
availability separately from page-context events, so provider-private data is
not required merely to prove that a capability is available.

Refresh the local observation with `PUT /api/inventories/local`; inspect any
host's identity and Computer with `GET /api/nodes/{nodeId}`. This lets a browser
be an observed app on a desktop, mobile, or cloud Computer rather than
requiring it to be modeled as a node by default.

When a Pocket Item declares an external use such as `uses.link`, its ordinary
Item view exposes the derived `runtime.uses.link` state: eligible targets,
selected target, and whether it is unresolved, approval-required, ready, or
blocked. The public control surface is the generic Item action endpoint,
`POST /api/pockets/{pocketId}/items/{itemId}/actions`, with an action such as
`select-use`, `approve-use`, `reject-use`, `release-use`, or `invoke`. Link
bindings and contexts remain typed internal resolver state; the selected Link
Package owns provider-specific commands.

Examples:

- primary macOS `xalletd`: `nodeKind=host`, `peerRole=main`,
  `placement=device`, capabilities include
  `core.runtime` and `workload.supervision`.
- Chrome extension attached locally: `peerRole=link`,
  `parentNodeId=<host-node>`, `placement=device`, `platform=chrome`,
  capabilities include `browser.context` and `browser.index`.
- Chrome extension routed through a remote Guest: `peerRole=link`,
  `parentNodeId=<guest-node>`, `placement=device`, `platform=chrome`. It
  performs browser actions locally while the Guest Sync peer is its gateway.
- iOS app: `peerRole=link`, `placement=device`, `platform=ios`, capabilities
  include `mobile.shareSheet` and `approval.prompt`.
- Guest `xalletd`: `nodeKind=guest`, `peerRole=sync`,
  `parentNodeId=<host-node>`, `placement=remote` or `device`.
- Third-party sync provider: `peerRole=sync`, `placement=remote`,
  `platform=<provider>`, capabilities include `sync.storeForward`.

## Entity Node Graph

Every Node and Peer belongs to an Entity graph.

Minimum peer record:

- `node_id`
- `entity_id`
- `node_kind`: `host` or `guest` for an anchoring Main or Sync peer
- `peer_role`: `main`, `sync`, or `link`
- `parent_node_id`: the attachment/gateway Node for Guest and Link peers
- `placement`: `device` or `remote`
- `platform`: `macos`, `windows`, `linux`, `chrome`, `firefox`, `safari`,
  `ios`, a sync provider key, or another future platform key
- `capabilities`
- `public_key`
- `trust_level`
- `last_seen`
- `sync_cursor`

The product rule is:

```text
One Entity, many Nodes, and many attached peers.
Node kind names where a peer belongs; peer role names its responsibility.
Capabilities define specific behavior.
Grants define authority.
Sync peers can store and forward sealed data until target peers are online.
```

## Sync Model

The durable sync model is append-only, signed, and cursor-based. Main and Sync
peers exchange full control-plane mutations through registered `sync.control`
endpoints and apply deterministic last-writer conflict resolution. Link peers
can still contribute browser/mobile events without storing the whole wallet.

The runtime API supports two directions:

- `GET /api/sync/events?after=<eventId>&limit=<n>` reads the local control log
  by cursor.
- `POST /api/sync/events` ingests a batch from a registered `paired` or
  `trusted` source node. The receiving node assigns local monotonic event IDs
  and preserves the remote trace as `sourceNodeId` and `sourceEventId`.
- `GET|POST /api/replication/events` exchanges signed entity, account,
  binding, grant, route, delivery, lease, and normalized-provider-event state.

## Discovery And Pairing

The runtime supports API-level discovery before network-level discovery:

- `GET /.well-known/xallet-node` and `GET /api/discovery` return the runtime's
  supported node kinds, peer roles, placements, primitive capabilities, and endpoint paths.
- `GET /api/identity` returns the runtime's durable local node identity public
  key. The private key is stored only in local `.xallet/state.json`.
- `POST /api/pairing/tokens` creates a short-lived pairing token scoped to an
  entity and optional allowed peer roles.
- `POST /api/pairing/claim` lets another peer submit the token with its
  descriptor and an Ed25519 signature. A successful Link claim is attached to
  the gateway that issued its token (`parentNodeId=<gateway-node>`), then
  registered as `trustLevel=paired`.

Pairing claims sign this newline-delimited payload with the joining node's
private key:

```text
xallet-pairing-v2
<token>
<nodeId>
<entityId>
<nodeKind>
<peerRole>
<parentNodeId>
<placement>
<platform>
<publicKey>
```

This supports local probing by browser extensions and configured remote probing
by sync providers. LAN discovery such as mDNS/Bonjour can later point clients at
the same discovery document.

Examples of syncable events:

- `NODE_REGISTERED`
- `NODE_SEEN`
- `ACCOUNT_LINKED`
- `GRANT_CREATED`
- `ROUTE_CREATED`
- `ROUTE_DISABLED`
- `EVENT_RECEIVED`
- `WORKLOAD_STARTED`
- `APPROVAL_REQUESTED`
- `APPROVAL_DECIDED`

A sync provider should provide reachability and durability, not automatic
ownership over local private resources. For third-party sync nodes, prefer
sealed envelopes: encrypted payloads with routing metadata and delivery state.

## Interface Responsibilities

### Desktop Application

The desktop app is a device **Link peer**. In a host build it launches,
embeds, or supervises the local `xalletd` **Main peer**, then registers itself
under that Host Node through the local gateway API. The two processes share a
trusted operating-system user boundary but remain separately visible in the
Entity graph.

A packaged host build ships its own `xalletd` binary and read-only registry
resources inside the application bundle. Mutable Entity state lives in the
user's Xallet application-support directory, never beside the app bundle. This
lets the installed app start its Main peer without a checked-out workspace.
Desktop build outputs are collected under the workspace root's `dist/desktop/`:
web assets, the staged daemon, and the platform bundle all remain there.

The desktop app opens to the product-level Main-peer Home. It establishes the
Entity, Profile, and first managing Identity; shows the one-time recovery phrase
for offline backup; can save its non-secret recovery kit through the native save
dialog; and shows the local Computer's safe health, capability, and Activity
views through `/v1`. It may enroll an Identity passkey when its webview supports the browser WebAuthn
ceremony. A desktop-launched daemon includes only its loopback and local Tauri
origins in the default passkey policy; an operator may provide a stricter
`XALLET_PASSKEY_ORIGINS` configuration. The older gateway console remains
available as advanced diagnostics:
local node identity, pairing tokens, registered nodes, runtime details, and
the control-plane sync log.

It owns the UX for:

- connected accounts and provider identities
- node registry and peer pairing
- grants, approvals, routes, and audit
- local workload health, logs, ports, and secrets
- sync status across device and remote nodes

### Browser Extensions

Browser extensions are device **Link peers** with browser capabilities. They
should work locally when no Main or Sync peer is online, queue safe link events,
and register or flush through a Host or Guest gateway when one becomes
reachable.

The browser hub keeps a stable local Ed25519 peer identity, discovers a desktop
or Guest gateway, submits signed pairing claims, and flushes queued Link events
after pairing. Browser-use is a capability implemented by this Link Package;
its tabs, page context, scripting, DOM extraction, and screenshots remain at
the browser edge. Its visible interface is an extension-action popup focused
on peer state and pairing, not a page-injected floating panel.

### iOS App

The iOS app is a device **Link peer** with mobile capabilities. It should provide
share-sheet actions, Safari extension surfaces, approval prompts, notification
interactions, camera/files access when granted, and device presence.

### Sync Providers

Sync providers are remote **Sync peers** with store-and-forward capabilities.
They can hold data for delivery to another peer when that peer is offline. They should
not need broad access to raw private data; encrypted envelopes are the preferred
shape for anything sensitive.
