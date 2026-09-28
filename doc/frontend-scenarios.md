# Xallet Frontend Scenarios

Xallet supports mobile SDK integrations, a native desktop surface, and a web
browser surface. Each integrated client is a peer in the entity graph with its
own Node attachment, peer role, placement, and capabilities. This document
enumerates the scenarios each surface must cover and how those scenarios map
back to the core use cases in [USECASES.md](./USECASES.md).

Topology semantics:

- A Host Node is anchored by an `xalletd` Main peer; it runs the shell and
  decides grants, routes, audit, and sync.
- A Guest Node is anchored by an `xalletd` Sync peer; it synchronizes through
  its parent Node and can provide authorized runtime capabilities.
- Desktop, browser, and mobile clients are Link peers. They expose narrow
  browser/device/provider capabilities without owning the wallet control plane.

## 1. Mobile SDK Integrations

Xallet does not ship a mobile application. An iOS, Android, React Native,
Expo, Flutter, or other mobile product integrates the relevant SDK layers and
provides its own UI, navigation, lifecycle, permission prompts, and storage
configuration.

### 1.1 Link Peer

- `@xallet/link` supplies portable discovery, enrollment, synchronization, and
  event-delivery behavior through injected platform adapters.
- `@xallet/mobile/expo/link` supplies the optional Expo bridge for protected
  identity, signing, pairing custody, and the native capability inbox.
- `@xallet/mobile/expo/keyboard` and `@xallet/mobile/expo/share` expose focused
  APIs over the native keyboard registry and capability inbox.
- Native and Flutter integrations bind the same Swift/Kotlin engine contracts
  through platform-specific adapters rather than importing the Expo bridge.

### 1.2 Mobile Extensions

- `@xallet/mobile` supplies validation, registry lifecycle, and a
  sanitized keyboard projection with caller-provided storage and time.
- `@xallet/mobile/expo/plugin` installs the iOS keyboard and share targets
  during Expo prebuild; Android components are contributed by the native
  module manifest.
- The iOS share and keyboard target sources are colocated under
  `pkg/frontend/exts/mobile/ios/` for consuming applications to add
  to their own Xcode project and app-group configuration.
- Consuming applications own consent, enablement, UI, and routing for incoming
  extension events.

### 1.3 Nearby and Passport

- `@xallet/nearby` supplies portable Nearby link and file-list protocols;
  `@xallet/mobile/expo/nearby` supplies the optional Expo native host bridge.
- `@xallet/passport` supplies portable Browser Passport records and workflows;
  the consuming application provides platform eligibility, entitlements,
  protected storage, and presentation.

## 2. Native-Desktop

`pkg/frontend/apps/desktop` (Tauri + Rust + React/Vite). A Link peer
that runs beside the local `xalletd` Main peer on a Host Node and provides the
gateway console UI.

### 2.1 Main-peer Home

The initial desktop route is the product-level Main-peer Home, backed only by
`/v1`: Entity setup without requiring a name, one-time recovery-phrase backup, native recovery-
kit export, optional passkey enrollment, local Computer health, capabilities,
and safe Activity. It does not keep a recovery phrase, recovery passphrase, or
derived seed after the setup flow finishes.
The desktop app remains a Link peer: it controls the local `xalletd` Main peer
without becoming that peer itself.

### 2.2 Advanced Gateway Console

- **Adapters/Router/Nearby/Nodes/Targets/Events/Logs/Browser** views via
  `main.tsx`. The `RoutingConsole` component (`RoutingConsole.tsx`) exposes
  entity management, account links, grants, routes, deliveries, quarantine,
  audit, bindings, endpoints, and replication peers via the gateway API
  (`http://localhost:8090`).
- The desktop console is the *control surface* for the entity: user creates an
  entity, links accounts, grants hooks, builds routes, inspects deliveries,
  and reads audit.

### 2.3 Host Discovery + Local Nodes

`desktopBridge.ts` (Tauri `invoke`) pulls: services with registry targets
(`DesktopTarget`: list of registry runners and their state), running
services (`DesktopService`), gateway status/health, nodes, profiles, sync
events, and browser extension status.

### 2.4 Managing Browser Extension Links

Every Desktop build runs `npm run build:extensions`, which creates a portable
catalog in `dist/extensions`. It contains the Browser Link and every independent
spoke for Chromium and Firefox, each with its own `INSTALL.md`. The packaged
Desktop app carries that catalog as a resource; it does not rely on Node, npm,
or a source checkout being present on the user's computer.

The Browser Links view detects installed browsers and lets the user save the
appropriate extension folder to `Desktop/Xallet Extensions`. Chromium folders
are ready for Chrome, Edge, Brave, and Arc through **Load unpacked**. Firefox
folders work with **Load Temporary Add-on**; a permanent Firefox release still
requires Mozilla signing. Safari is intentionally not presented as an unpacked
install because it needs a separately signed native Safari extension container.

### 2.5 Sync Events Timeline

Desktop `main.tsx` subscribes to the sync event timeline (`syncEvents`) and
renders each control event: heartbeat, pairing, routing, audit — this is the
copilot-facing record of what happened across the entity graph.

### 2.6 Nearby Host Files

`nearby.rs` (Rust) exposes the host side of Nearby: list/share snapshots,
offer files, approve peers, pull the OS clipboard, and receive file offers
from mobile peers.

### 2.6 Tauri + xalletd control-plane

The desktop is the primary *control-plane placement* for `xalletd`: it embeds
or supervises a local runtime, its API (entities, account-links, grants,
routes, deliveries, audit, [replication peers], applications, node input) is
exposed to the console.

## 3. Web-Browser Surface

Two kinds of web-browser surfaces:
- the **browser extension itself** (hub) in `pkg/frontend/apps/web`
  (WXT def 'Xallet'), and
- **mods** in `pkg/frontend/mods/*`, independent, stand-alone spokes distributed
  separately from the hub.

### 3.1 Browser Extension Hub (Link peer)

The hub background (`entrypoints/background/index.ts`) builds a
`HubRuntimeState` for the extension: `linkNode` (local identity), `browserUse`,
`peers` (matched/paired nodes), plus a `BROWSER_USE_COMMAND` request type
covering `open_url`, `get_active_tab`, `observe_page`, `click`, `type`,
`extract_text`, `run_script`, `screenshot` — the browser-use capability set.

The popup (`entrypoints/popup/App.tsx`) shows:
- pair form (host URL default `http://127.0.0.1:8090`, entity ID default
  `entity-local`), pairing/scan UI, and reads `HUB_RUNTIME_STATE_UPDATED`
  messages to render live hub state.

Scenario: *User opens a site, selects a service that wants to run a
`BROWSER_USE_COMMAND`. Host desktop sends the command; the extension handles
openUrl / click / type / takeScreenshot, and returns the result to the host.*

### 3.2 Mods / Spokes (independent capabilities)

Each mod is its own extension build (own `wxt.config.ts`, own UI, distributed
separately), speaking `XalletSpokeSDK`.

Concrete spokes:

- **xallet-spoke-browser-use**: the browser automation adapter for the hub —
  opens URLs, gets the active tab, observes the page, clicks, types, extracts
  text, runs scripts, and screenshots; listens via `onMessageExternal` so a
  cloud host or desktop node can drive the spoke directly.
- **xallet-spoke-content-blocker**: adblocker, counts blocked requests,
  filter-lists, bypass domains, UI at `entrypoints/blocker-ui`.
- **xallet-spoke-nodepod-runtime**: in-browser Nodepod process runner; picks a
  registry service manifest
  (`listRunnableRegistryServicesForBrowser`), boots a Nodepod process, runs
  it, and exposes runtime UI.
- **xallet-spoke-notes**: stores `{text, url}` notes; popup `ADD_NOTE`;
  exposes list for other nodes.
- **xallet-spoke-policy-index**: discovers privacy/terms/cookies/legal links
  per visited site, archives into site records (`SiteRecord` policy
  discovery/missing), and surfaces in an index UI.
- **xallet-spoke-presence**: scans the visited sites for a tracked asset
  (presence); tracks what "assets" are present in the current tab (e.g. video
  stream chat widgets).
- **xallet-spoke-provisioner**: UI-less/host-facing to issue/push
  provisioning events to the host.
- **xallet-web-container-runtime**: lightweight container/lab runtime inside
  the browser extension (`runtime-ui` entrypoint).

All spokes are Link peers: they present local/browser capability but do
not own the control plane; they route commands and events through the hub /
host via `@xallet/browser-ext`.

## Cross-Surface Mapping

The table, across all surfaces, shows which scenarios matter per peer type.
Secrets stay device-browser / device-mobile local; peers only expose
scoped capabilities and sync cursors (see USECASES.md § 6).

| Scenario category | native-mobile | native-desktop | web-browser (hub + spokes) |
| --- | --- | --- | --- |
| Browse + open URLs | Browser tab, default-browser role | auto on browser launch | `open_url` + active tab |
| Pair with a Node gateway | Link tab pairing claims | auto-launch | pairing form in popup |
| Read scoped browser state | capability Inbox | portal (gateway state) | `observe_page` `extract_text` |
| Command/action | share/share-ext + keyboard ext | console, windows, nodes | `BROWSER_USE_COMMAND` |
| Boundary/capability | inbox / pending capability events | nodes, targets, grants routes | hub state peers/cap-heads |
| Nearby / files | Nearby tab | Nearby tab host side | — |
| Notes / archived | notes via share-capability | — | notes spoke |
| privacy/consent | — | — | policy-index + content-blocker spokes |
| Node/nodepod runtime | mobile runtime lifecycle | host supervision + logs | nodepod runtime spoke |

## Verification Notes

- Affects `@xallet/runtime` types (node, sync, caps): compile
  `npm --workspace @xallet/runtime run compile`.
- Changes to desktop companion code: run the owning workspace build.
- Manual scenario smoke test: build the extension and one mod (e.g. browser-
  use), pair the hub to a local host, send one browser-use command from
  desktop, then confirm a sync event + audit entry in the desktop console.
