# Repository Guidelines

## Product Frame
- Xallet is a wallet for digital life: a control and command center for digital accounts, provider identities, account data, services, and user-authorized actions.
- Treat social accounts, financial accounts, browser profiles, storage accounts, WhatsApp, Telegram, browser extensions, local scripts, webhooks, and model runtimes as provider adapters into Xallet.
- Xallet is library-first software. Its primary artifacts are the Kernel,
  versioned protocols and transports, backend SDKs, frontend/native SDKs, and
  extension libraries that other software can compose. `xalletd` and `xallet`
  are reference headless distributions of those libraries, not the definition
  of Xallet itself.
- The distribution goal is application libraries and composable binaries.
  Libraries let applications embed Xallet identity, graph, policy, capability,
  Package, and peer behavior. Binaries provide ready-to-run Nodes, clients,
  Interfaces, and Package processes over the same contracts. Do not turn these
  artifacts back into one required first-party application.
  Existing Xallet applications are reference consumers; reusable behavior
  belongs outside their screens and app-specific modules. See
  `doc/sdk-and-extension-model.md` for the accepted direction and extraction plan.
- An integrating application may enroll as a Link peer with its own protected
  identity and user-granted capabilities. Importing an SDK does not enroll or
  authorize a peer. Browser Passport imports browser data; credential and
  session connections require separate supported adapters and scoped grants.
- `xalletd` is the Xallet shell/node runtime. It is the Main peer on a Host Node or the Sync peer on a Guest Node, including inside/beside macOS, Windows, Linux, and cloud/server placements.
- The backend owns the independently installed `xalletd` binary and per-user
  OS service definitions through `backend/sdk/runtimeinstall` and the
  `xallet service` commands: macOS `com.xallet.plist` (label `com.xallet`),
  Linux `xalletd.service`, and Windows `Xallet Runtime`. The OS supervises the
  daemon. Clients only connect; they must not bundle/build/spawn `xalletd`,
  generate service definitions, or register/uninstall its service. Client
  closure or removal must not affect the backend or its durable state.
- Native applications, browser extensions, and mobile clients may enroll as
  Link peers. Xallet does not ship an official desktop application; the
  repository's reference local distribution is the independently installed
  `xalletd` daemon plus the headless `xallet` CLI. Optional clients attach to that
  runtime and never own or supervise it. Capabilities describe the specific
  browser, mobile, runtime, and store-forward behavior.
- Xallet owns the Entity graph, Profiles, managing Identities, provider account links, peer membership, routing, grants, approvals, audit, runtime placement, sync cursors, and workload state. A Profile is the user-facing subject within an Entity; a managing Identity is distinct from a peer's cryptographic identity.
- Entity ownership is optional for local monitoring. A fresh `xalletd` starts in
  `observe` mode, persists only its privacy-safe local Computer graph under the
  stable local peer identity, and creates no Entity, Profile, managing Identity,
  or Node membership. `PUT /v1/entity` claims that same Computer and history,
  changing the runtime to `control` mode. Pockets, actions, permissions,
  pairing, routing, sync, and remote access require ownership.
- Seed-owned Entities certify the first Main peer with a public
  `xallet.entity-peer-authority.v1` binding. The seed-derived Entity key signs
  the peer ID, role, and public key during creation or recovery and is then
  cleared; routine runtime signing continues to use the peer's independently
  protected local key.
- Main-peer key custody is platform-specific: macOS uses login Keychain,
  Windows uses CurrentUser DPAPI, and Linux currently exposes the explicit
  permission-scoped file provider because no universal headless Secret Service
  exists. Private key bytes must never enter runtime state or subprocess
  arguments.
- Software vocabulary: every software unit observed on a Computer is a Package. Packages are categorized by role: Organizer (shells, webviews, native displays, virtualizers, and similar environment coordinators), Manager (browsers, installers, package managers, and container managers), Builder (language runtimes and execution engines), or Worker (software capable of performing an active task). Active runtime units are Packs; Container is a Pack kind managed by a Manager, not a Package role. The retired generic runtime term is not a product concept.
- Packs are the product-facing name for active runtime units. A Worker Pack is
  an active Worker Package instance; a Container Pack is a Manager-created
  isolation boundary. A Computer exposes Packages, Packs, and Packets.
  Containers are Pack kind `container`, not a fifth Package role or a separate
  Computer inventory branch. A Pocket Load may contain both kinds; direct and
  virtual-Computer execution remain valid placements.
- Computer environment vocabulary: every observed non-software unit made
  available to work is a Packet. Packets are categorized as Volume, Network,
  or Peripheral. A Packet is not a Package role and is not a generic synonym
  for CPU/memory limits, HTTP resources, provider-native objects, or network
  traffic. Product APIs and clients use `packet`/`packets` for this branch.
  Organizer Packages report privacy-safe Packets through `xallet.packet.v1`;
  native paths, addresses, interface names, serials, and provider IDs remain
  inside the Package process. Packet observers are discovered from their
  `packet.observe.volume`, `packet.observe.network`, or
  `packet.observe.peripheral` capability; do not reserve a Packet kind to a
  hard-coded Package ID, and allow multiple selected observers per kind.
- Package graph relationships use only `provides`, `requires`, `hosts`,
  `creates`, `contains`, `observes`, and `uses`; capability or role requirements
  that do not name a graph object remain structured requirements.
- When a product or nomenclature decision becomes clear, update the relevant product and architecture documentation in the same change. Treat that documentation as a durable part of the implementation.
- Backend composition: the **Xallet Kernel** owns identity, trust, graph, capability, event, audit, reconciliation, and plugin supervision. `xalletd` is the independently distributed daemon that runs the Kernel on a Node. Provider-specific behavior is installed as Package plugins and selected through a `RuntimeComposition`; do not bundle provider implementations directly into the Kernel.
- Platform extensions contribute behavior to Xallet itself and are separate
  from observed or managed Computer Packages. Their contribution points are
  API interfaces, policy evaluators, event processors, storage backends,
  transports, and advisory scheduling. Use `backend/protocol/extension` for
  strict descriptors, selections, and host-bound invocation envelopes; use
  `backend/extensions/host` for admission/lifecycle/generation fencing. A
  descriptor or artifact never creates grants, peer membership, or authority.
  Existing HTTP Package manifests are a transitional selection seam, not an
  extension grant or a Package-role taxonomy for extensions.
- Backend project boundaries: code related to one Package, Interface, Transport, or kernel concern must live in its own scoped project directory. Package projects communicate with the kernel and with trusted remote Nodes only through versioned IPC/RPC contracts; they must not import another Package's private implementation or access kernel databases directly.
- Plugin surfaces are explicit: observation, action, reconciliation, interface,
  event-source, event-consumer, storage, and transport. A plugin request must
  carry its selected surface and scoped Package/Node/Worker/Container/approval
  identity when those identities apply.
- Secret access uses declared capability-scoped references only; secret values
  stay in the host's secret manager or Package process environment and never
  enter normal plugin request/response payloads.
- Standing Permission lifecycle is explicit: `disable` is reversible, while
  `revoke` is terminal. Approval decisions and Permission lifecycle changes
  cross the public API as durable Operations.
- Accepted or running Operations interrupted by a daemon restart become
  `blocked` with a privacy-safe `runtime_restarted` reason and may be retried;
  `requires_approval` and terminal Operations retain their durable state.
- Package lifecycle is host-owned: expose configured/starting/ready/stopped/
  failed state, health, restart/failure counts, and safe timestamps; provider
  code must not own kernel lifecycle state.
- Installed software and ready execution are separate facts. When a Pocket
  needs an installed Manager to start its runtime service, resolve a Package
  that provides `package.activation` plus the requested capability. The
  reusable environment-activator driver returns a bounded
  `xallet.package.activation.v1` plan; kernel approval and the Host Broker
  must authorize that exact native process before apply. Provider names,
  commands, paths, and readiness probes belong to registry config and the
  Package process, never to xalletd. Xallet does not automatically stop a
  provider it may not own.
- Native Package actions are fail-closed through the Host Broker after kernel
  admission. The broker issues a short-lived permit bound to the exact typed
  process, filesystem, network, display, or peripheral intent; the consuming
  Package validates that permit immediately before touching the OS. Captured
  content, typed text, network payloads, credentials, and provider secrets
  never enter the Host request.
- Process and filesystem permits carry the broker-resolved canonical native
  target (and process working directory when one is requested). A consuming
  Package must use those values rather than resolving the requested command or
  path again; symlink removal and implicit all-interface network listeners are
  denied.
- Prefer local runtimes for private account sessions, browser/device context, files, and local models. Prefer cloud runtimes for durable webhooks, APIs, and always-on integrations.
- SQLite schema evolution belongs to the scoped
  `backend/components/workers/database-migrator` Package. It uses PHP
  `illuminate/database` and communicates with `xalletd` through the
  `xallet.database.v1` JSON-lines IPC contract. Do not add new durable schema
  migrations to Go; the Go migration path is retained only for tests and
  in-process memory callers until those callers use the Worker too.

## Project Structure & Modules
- `backend/cmd/xalletd/`: Go runtime daemon entrypoint.
- `backend/internal/runtime/`: current kernel migration source: registry loading, host/workload catalog, state, supervision, and HTTP API.
- `backend/components/`: independently scoped Organizer, Manager, Builder, and Worker Packages; each communicates through `backend/protocol`.
- `backend/protocol/`: versioned neutral Package wire contracts.
- `backend/transport/`: local IPC and authenticated remote RPC implementations.
- `backend/sdk/`: deliberately named public SDKs shared by independent
  Packages; SDKs may depend on protocol/transport but not on kernel internals.
- `backend/components/`: independently scoped Xallet capability projects, each communicating with the kernel through protocol and IPC/RPC boundaries.
- `frontend/exts/browser-extension/`: the Xallet browser extension (hub) for browser capabilities and runtimes.
- `frontend/exts/ios-share-extension/` and `frontend/exts/ios-keyboard-extension/`: native iOS app-extension sources, built/tested independently and imported into the mobile app at prebuild.
- `frontend/mods/`: independent, stand-alone browser spokes and runtimes distributed separately from the browser extension.
- `backend/components/organizers/computer-observer/`: Organizer Package for
  placement-safe host Computer environment observation.
- `backend/components/organizers/host-broker/`: Organizer Package for
  identity-bound native capability enforcement after kernel admission.
- `src/lib/runtime-core/`: shared manifest, registry source, host capability, and runtime state types for JS clients.
- `src/lib/runtime-abi/`: stable C declarations for native runtime and registry contracts.
- `frontend/libs/browser-ext-sdk/`: Hub/spoke messaging SDK.
- `backend/components/organizers/webview-organizer/`: the standalone Webview
  Organizer Package for CDP and page-scene sessions.
- `backend/components/organizers/filesystem-observer/`: the standalone
  Filesystem Observer Organizer Package for host and OCI usage probes and the
  privacy-safe system Volume Packet.
- `backend/components/organizers/network-observer/`: the standalone Network
  Observer Organizer Package for declared HTTP health probes and the
  privacy-safe aggregate Computer Network Packet.
- `backend/components/organizers/display-observer/`: the standalone Display
  Observer Organizer Package for host display readiness and the privacy-safe
  Display Peripheral Packet.
- `backend/components/organizers/software-probe/`: the reusable generic
  Package Observer driver. Registry configuration supplies software
  candidates and relationships; the kernel has no software-family catalog.
- `backend/components/managers/environment-activator/`: the reusable Manager
  driver that makes an installed execution provider ready after Pocket
  approval and Host Broker enforcement.
- `infra/registry/services/`: development filesystem source for service manifests; runtime hosts must resolve through xalletd registry sources.
- `infra/registry/schemas/`: JSON schema for service manifests.
- `workloads/`: portable workload starters such as the Telegram webhook adapter and local script runner.
- `backend/components/workers/process-runner/`: the standalone Worker Package
  that owns long-running native process handles over persistent Package IPC.
- Managed OCI workloads are declared directly in `infra/registry/services/` and are
  executed by `xalletd` through Docker, Podman, or Apple Container adapters.
- The approved local-script Worker Package is
  `backend/components/workers/script-runner/`, with executable entrypoint
  `backend/cmd/xallet-package-script-runner`.

## Build, Test, And Development Commands
- Install JS workspace deps: `npm install`.
- Build all JS workspaces: `npm run build`.
- Build the standalone headless CLI: `npm run build:cli`.
- Build the independently distributed daemon: `npm run build:daemon`.
  Build the daemon, CLI, registry Package drivers, and locked database-migrator
  Worker together with `npm run build:backend`. These builds do not install or
  start OS services. `xallet service install`/`upgrade` receives
  `dist/database-migrator` as `--migrator-dir` and installs it beside the
  daemon; a durable installation must never rely on a repository-local
  Composer vendor directory.
- Compile shared runtime types: `npm --workspace @xallet/runtime-core run compile`.
- Build all registry Package drivers referenced by the manifests:
  `npm run build:packages`. Package definitions are declarative; multiple
  definitions may share one driver executable.
  Built drivers belong in root `dist/packages/`, not `backend/bin/`.
- Run backend tests: `cd backend && go test ./internal/runtime ./cmd/xalletd`.
- Backend installation is owned by the headless CLI: `xallet service install`
  copies `xalletd`, registry files, reusable Package drivers, and the database
  migration Worker into the
  stable Backend layout; `service upgrade`, `status`, `start`, `stop`, and
  `uninstall` manage that installation and preserve the separate State root.
  `service cleanup-legacy` or explicit `--replace-legacy` handles only the
  old development `com.xallet.runtime` registration on macOS.
- Managed OCI workloads are activated by submitting desired state through a
  Xallet client or the `xalletd` control-plane API. Do not add Make targets or
  shell scripts that directly own workload lifecycle.

## Service And Routing Conventions
- Registry manifests in `infra/registry/services/*.xallet.yaml` describe adapters and workloads: metadata, capabilities, secrets, ports, health checks, and runner targets. `xalletd` may also load the same contract from a bundle or remote registry.
- Registry manifests in `infra/registry/plugins/*.xallet.yaml` describe
  Package identity and behavior declaratively. Use `driver` to select a
  reusable scoped implementation and `config` for non-secret driver
  configuration. Do not create a new executable merely because a new Package
  definition is added; add a new driver only when a separate process boundary,
  native dependency, lifecycle, privilege, or security policy requires it.
  The kernel validates the config envelope; drivers must strictly decode and
  validate their own typed config and reject unknown fields.
- Do not hardcode cloud provider host names in runtime code. Use manifest runner keys as dynamic host targets; prefer the generic `deploy-command` driver for new cloud providers unless a provider-specific driver is truly needed.
- Keep node semantics explicit: desktop/cloud runtimes use `role=host`, browser extensions and iOS use `role=link`, and sync providers use `role=sync`.
- Model multi-node behavior around an entity node graph with stable node IDs, role, device/remote placement, capabilities, trust level, `last_seen`, and sync cursors.
- Keep adapters replaceable. Adapter code should capture provider events or expose provider capabilities, then hand normalized requests to Xallet.
- Keep backend scope tight: `backend/internal/runtime` is the active backend core. Add new backend packages only when they support the gateway control plane directly.
- Standalone Package projects under `backend/cmd/xallet-package-*` and
  `backend/components/` may import public `backend/protocol` and
  `backend/transport` contracts plus explicitly documented public SDKs. They
  must not import `backend/internal/*`, `backend/kernel`, another component's
  private directory, or a direct database driver. Package state changes and
  observations cross the wire; the database-migrator Worker is the explicit
  schema-evolution exception and is not a runtime state store.
- Removed Proof of Presence, portal, radar, pager, mirror, Postgres, and Redis
  code should not be reintroduced unless they become explicit registry
  workloads again. The SQLite migration Worker is an explicit backend Package
  and is documented separately.

## Coding Style & Naming
- Go: run `gofmt`; keep runtime handlers small and table-test registry/host behavior.
- Rust: run `cargo fmt` and `cargo clippy` in native SDKs and extensions; keep
  client bindings thin and delegate durable runtime behavior to `xalletd`.
- TypeScript/React: keep strict types; components in PascalCase, hooks/utilities in camelCase.
- Service manifests: use stable lowercase IDs, explicit capability strings, and runner messages that explain why a target is local, cloud, browser, or unsupported.
- CSS: keep UI dense, functional, and consistent with the desktop console style.
- Avoid hard-coded secrets; use env keys and registry `secrets` metadata.

## Testing Guidelines
- Add Go unit tests alongside runtime code (`*_test.go`), preferably table-driven.
- For runtime/service manifest changes, compile `@xallet/runtime-core` and run `cd backend && go test ./internal/runtime ./cmd/xalletd`.
- For Package entrypoint or composition changes, run `npm run build:packages`
  and verify the selected composition's executable-backed startup smoke.
- For frontend console changes, run the owning workspace build or compile script.
- Before pushing infrastructure-facing changes, run the relevant managed OCI
  workload through `xalletd` when a compatible local engine is available.

## Commit & PR Guidelines
- Use Conventional Commit prefixes (`feat:`, `fix:`, `chore:`, `docs:`, `refactor:`). Scope when clear, for example `feat(runtime): add gateway route metadata`.
- Keep commits small and focused; include notes on manifest schema or runtime API changes in the body.
- PRs should describe intent, list main changes, and mention verification commands such as `npm run build` or `go test ./...`.

## Environment & Operations
- Copy `.env.example` to `.env` when present and fill only local/dev values. Never commit real tokens, private sessions, or QR exports.
- WhatsApp session persists in the `whatsapp_data` volume; remove the volume only when intentionally forcing re-auth.
- Telegram and cloud webhook targets should be configurable through env or registry metadata.
