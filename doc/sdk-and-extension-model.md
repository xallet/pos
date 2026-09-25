# SDK and Extension Model

Status: Accepted direction; SDK extraction and credential integration are planned.

Xallet is library-first software distributed through its Kernel, versioned
protocols and transports, reusable backend SDKs, frontend/native SDKs,
extension libraries, declarative Package definitions, and reference binaries. Application
developers incorporate the capabilities they need and provide their own user
experience. Existing Xallet applications serve as reference consumers and
integration fixtures; they are not Xallet's primary product boundary and are
not required to use Xallet.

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

## SDK responsibilities

| Surface | Responsibility |
| --- | --- |
| Backend application SDK | Access the public control-plane API, Computer graph, Operations, permissions, and events from a server, CLI, or desktop integration. |
| Package author SDKs | Implement reusable drivers through public protocol/transport helpers, with no access to kernel internals or another Package's private code. |
| Frontend/native peer SDK | Manage an application's Link identity, enrollment, declared capabilities, command handling, and event delivery within platform lifecycle rules. |
| Capability extensions | Supply optional browser, account, or device behavior through the peer SDK and the relevant platform/provider adapter. |

These are responsibilities, not a requirement for one new library per row or
per programming language. The existing `backend/sdk/` supplies Package author
helpers; `src/lib/runtime-core/` supplies shared types; and
`frontend/libs/browser-ext-sdk/` supplies browser Hub/spoke messaging. A general
application peer SDK and a reusable Browser Passport SDK still need extraction.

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

Browser Passport is the first concrete SDK extraction candidate. Its current
implementation lives in the mobile application's `modules/xallet-link-engine`
and `services/browser-passport.ts`. The bridge imports app-owned types through
`@/services/...`; Swift import handling also depends on Expo lifecycle glue,
the capability inbox, and the app's encrypted passport store.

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

- [ ] Extract shared Link identity, enrollment, capability, and event interfaces
  into libraries usable without Xallet application screens or app import aliases.
- [ ] Extract Browser Passport record types and its native import/store logic;
  inject storage namespaces, lifecycle/presentation hooks, and event delivery.
  Keep Expo/React Native bindings as thin optional adapters.
- [ ] Make the existing mobile application consume those libraries, preserving
  local encryption, entitlement checks, one-time transfer handling, and consent.
- [ ] Add an independent minimal host-app fixture with its own identifiers and
  storage configuration; verify both apps build from the same libraries.
- [ ] Verify each enrolled app has an independent peer identity and permissions,
  and that local use or Hub participation is not mistaken for enrollment.
- [ ] Prove Browser Passport import on an eligible real device, including
  unavailable, cancelled, interrupted, and restarted flows. Verify that app A's
  records cannot be read by app B through the SDK without an explicit grant.
- [ ] Define a separate account connection extension with supported-provider
  availability and tests for credential custody and revoked access before
  advertising credential/session import support.

This decision establishes the extraction boundary. It does not mark these SDKs
as published or the credential integration as implemented.
