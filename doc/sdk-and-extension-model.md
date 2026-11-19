# SDK and Extension Model

Status: Accepted direction; the first reusable mobile SDK extraction is implemented. Credential and session integrations remain planned.

Xallet is library-first software distributed through its Kernel, versioned
protocols and transports, reusable backend SDKs, frontend/native SDKs,
extension libraries, declarative Package definitions, and reference binaries.
Application developers incorporate the capabilities they need and provide
their own user experience. Xallet does not ship a first-party mobile
application; mobile delivery is through SDKs, native modules, and platform
extension sources.

The distribution contract has two equal outputs:

- **Application libraries** embed Xallet identity, peer enrollment, graph,
  policy, capability, Package, and event behavior into another product.
- **Composable binaries** run the Kernel Node, command-line clients,
  Interfaces, and Package processes independently over the same versioned
  protocol and transport contracts.

Libraries do not grant authority merely by being imported, and binaries do not
become a monolithic Xallet application merely because they are shipped together.

The application-facing extensions described here are distinct from platform
extensions that contribute behavior to `xalletd` itself. Platform contribution
contracts, execution modes, and trust boundaries are explored separately in
the proposed [Platform Extension Contracts and Execution Plan](plans/platform-extensions.md).
Neither extension boundary is a new role in the observed Package graph.

Definition support is also extension-distributed: Compose, Dev Containers,
GitHub Actions, Servflow and future integrations are independently installed
and selected, not bundled into or required dependencies of Xallet core. A
definition extension supplies format recognition, parsing and a default Pocket
plan; Xallet validates, admits and starts that Pocket through generic control
and execution contracts. Users should not need to rewrite the source definition
as a Xallet manifest. Required upstream engines remain separate execution
dependencies, not kernel implementations. The contribution contract and
external binding are planned, not existing runtime support; see
[Pocket Definition Interoperability](plans/definition-interoperability.md).

The proposed [Workload and WorkFlow adoption assessment](plans/workload-workflow-adoption.md)
maps Xallet's long-running execution and multi-step plan code to independent
libraries. Xallet retains control-plane authority and integrates those
components through selected Package and Host Broker boundaries.

## SDK responsibilities

| Surface | Responsibility |
| --- | --- |
| Backend application SDK | Access the public control-plane API, Computer graph, Operations, permissions, and events from a server, CLI, or desktop integration. |
| Package author SDKs | Implement reusable drivers through public protocol/transport helpers, with no access to kernel internals or another Package's private code. |
| Frontend/native peer SDK | Manage an application's Link identity, enrollment, declared capabilities, command handling, and event delivery within platform lifecycle rules. |
| Capability extensions | Supply optional browser, account, or device behavior through the peer SDK and the relevant platform/provider adapter. |

These are responsibilities, not a requirement for one new library per row or
per programming language. The existing `pkg/backend/sdk/` supplies Package author
helpers; `lib/runtime-js/` supplies shared types; and
`pkg/frontend/exts/browser-ext/` (`@xallet/browser-ext`) supplies browser
Hub/spoke messaging. The unified `@xallet/mobile` package is native-first: its
Swift and Kotlin engines own platform behavior, its contracts describe shared
state, and its `@xallet/mobile/expo/*` shims connect Expo to those engines.
Passport and Nearby protocol libraries remain separate capability packages.

Backend and frontend describe where developers integrate the code, not peer
authority. `xalletd` retains graph, trust, permissions, audit, routing, and
reconciliation ownership. Applications call public APIs and versioned peer
contracts. SDKs do not import kernel code or open its database.

Native and server applications connect to an independently installed backend.
Its binaries, registry, and per-user OS service definitions belong to backend
installation tooling; clients do not bundle or spawn a private daemon. See
[Runtime Installation](xallet-runtime-installation.md). Mobile and browser
integrations use Link
capabilities and platform lifecycle hooks to reach an authorized host; they
do not require a daemon inside every app. Applications may use local SDK
features before enrollment, subject to platform permissions. Entity ownership
is still required for pairing and Xallet control-plane actions.

## An application as a peer

An integrating application can become a Link peer through explicit enrollment:

1. Establish an application-installation identity in protected platform storage.
2. Request enrollment with an owned Xallet host using the existing pairing flow.
3. Declare its Package context and capabilities through the generic Link contract.
4. Receive scoped permissions before consuming or providing those capabilities.
5. Exchange commands and events under its own peer identity and grants.

The observed application Package, its running Worker, its Link peer identity,
and the person's managing Identity remain distinct. An SDK import alone grants
no membership or authority. Existing browser spokes may continue to operate
through their Hub; independent peer enrollment is a separate integration mode.
The generic [Link Package contract](link-package-contract.md) already supports
applications beyond browsers.

## Browser Passport and account connections

Browser Passport contracts and the portable import workflow are extracted as
`@xallet/passport`. Native transfer, entitlement checks, protected storage, and
presentation remain in app/platform adapters; the Expo implementation is part
of `@xallet/mobile/expo`.

Apple's BrowserKit transfer API covers history, bookmarks, reading lists, and
extension information. Its browser eligibility requirements apply to the
integrating app. Moving code into an SDK cannot grant those entitlements or
turn this API into a password, cookie, or authenticated-session importer.
See [Apple's browser transfer documentation](https://developer.apple.com/documentation/browserkit/transferring-browsing-data-to-another-browser).

Credential and session connections are a separate extension surface. A
provider adapter must declare what it can authorize or import through supported
platform/provider mechanisms. For example, Apple's
[web authentication session](https://developer.apple.com/documentation/authenticationservices/aswebauthenticationsession)
supports a consented service sign-in and callback; it does not expose a browser's
credential database. The provider-specific flow still needs implementation.

For these future account extensions, "Xallet managed" means that Xallet owns
the account connection metadata, permission decisions, authorized use, and audit.
Credential values stay with their designated protected local store or provider
process. SDK callers receive opaque connection references and permitted
operations. Ordinary graph records, Link event payloads, Host Broker requests,
and JavaScript bridges must not carry passwords, private keys, or session tokens.
Local storage and any granted transfer require explicit custody boundaries;
using the same SDK does not give unrelated apps a shared vault.

## First extraction and acceptance

- [x] Extract shared Link transport, discovery, enrollment orchestration,
  runtime state, and event synchronization into `@xallet/link`. The SDK
  accepts platform, identity, custody, inbox, clock, lifecycle, and fetch
  adapters and imports protocol contracts from `@xallet/runtime`.
- [x] Move protected peer identity, signing, pairing custody, capability inbox,
  and keyboard/native behavior behind the optional `@xallet/mobile/expo/link`
  Expo entrypoint. Nearby session hosting is exposed through the sibling
  `@xallet/mobile/expo/nearby` entrypoint. Focused keyboard and share shims are
  exposed through `@xallet/mobile/expo/keyboard` and
  `@xallet/mobile/expo/share`, while `@xallet/mobile/expo/plugin` installs the
  iOS extension targets during Expo prebuild. iOS
  Keychain and Android Keystore-backed app preferences remain scoped to the
  installing application; the app-group share extension continues to share
  only its explicit extension data.
- [x] Extract mobile extension validation, registry lifecycle, and keyboard
  projection into `@xallet/mobile` with injected storage and clock.
- [x] Extract Browser Passport record contracts and adapter workflow into
  `@xallet/passport`; platform transfer, entitlements, encrypted
  storage, and presentation remain native/app adapters.
- [x] Extract Nearby link validation, joining, status, and file-list protocol
  into `@xallet/nearby`; Expo file selection/transfers and native session
  hosting are exposed by `@xallet/mobile/expo/nearby`.
- [x] Remove the first-party mobile application so the supported mobile
  distribution boundary is the SDK packages, optional native adapters, and
  platform extension sources.
- [x] Add SDK builds and tests proving the libraries compile without Expo or
  React Native imports and that separately instantiated app peers and extension
  storage namespaces do not share identity or permissions.
- [ ] Add framework-specific integration harnesses outside the shipped app
  workspaces for Expo/React Native, native iOS/Android, and Flutter bindings.
- [x] Verify separately instantiated app peers have independent identity and
  pairing state; SDK construction alone does not enroll a peer.
- [ ] Prove Browser Passport import on an eligible real device, including
  unavailable, cancelled, interrupted, and restarted flows. Verify that app A's
  records cannot be read by app B through the SDK without an explicit grant.
- [ ] Define a separate account connection extension with supported-provider
  availability and tests for credential custody and revoked access before
  advertising credential/session import support.

This decision establishes the extraction boundary. It does not mark these SDKs
as published or the credential integration as implemented.
