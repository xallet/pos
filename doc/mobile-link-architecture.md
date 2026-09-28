# Mobile Link Architecture

Status: Accepted

## Decision

Xallet's mobile reference application uses React Native for its shared iOS and
Android UI. The distribution direction is reusable frontend/native SDKs that
other apps can incorporate, as defined in
[SDK and Extension Model](sdk-and-extension-model.md). Platform-native Link
engines written in Swift and Kotlin own device capabilities and communicate
with Xallet hosts through a versioned, language-neutral protocol. Extract shared
behavior from app modules before presenting it as an independently usable SDK.

The portable Link client is in `pkg/frontend/libs/link-sdk/`, and the Expo
bridge is in `pkg/frontend/libs/mobile-native-adapter/`. The mobile application
is the reference consumer and composition root. It is a `link` node, not a durable `host` for
`xalletd`, workload supervision, grants, route policy, or always-on sync.

```text
                    React Native application
             screens, navigation, state, approvals
                              |
                    typed link-engine facade
                              |
             +----------------+----------------+
             |                                 |
      Swift link engine                 Kotlin link engine
      Apple lifecycle                   Android lifecycle
      Keychain / App Groups             Keystore / services
      CoreBluetooth                     Android BLE
      Apple extensions                  Android intents
             |                                 |
             +------ Xallet link protocol -----+
                              |
                    xalletd / remote hosts
```

## Responsibility boundaries

React Native owns:

- screens, navigation, view state, and the shared mobile design system;
- account, provider, node, capability, grant, route, and approval presentation;
- user-initiated pairing and routing flows;
- typed calls to the link-engine facade.

Swift and Kotlin own:

- stable device node identity and access to protected key material;
- Bluetooth, nearby discovery, local networking, and background execution;
- notification actions, share targets, and platform extension coordination;
- native permission and application lifecycle handling;
- durable native queues required while JavaScript is suspended;
- platform implementations of link capabilities.

`xalletd` and remote hosts continue to own:

- entity and provider-account links;
- node membership, routing, grants, approvals, and audit;
- runtime placement, sync cursors, and workload state.

Native operations must survive React view reloads. React Native commands the
engine and observes snapshots or events; it does not drive low-level Bluetooth
characteristics, background loops, or cryptographic primitives.

### Mobile node identity

Mobile Link peers use Ed25519 identities compatible with the xalletd pairing
claim contract. React Native receives only the node ID, raw public key encoded
as unpadded base64url, creation time, and storage description.

- iOS stores the 32-byte Ed25519 private seed and identity metadata in
  Keychain using `AfterFirstUnlockThisDeviceOnly`.
- Android generates a 32-byte Ed25519 seed, encrypts it with AES-GCM, and
  stores the non-exportable AES wrapping key in Android Keystore. This keeps
  Ed25519 available below API 33 without persisting plaintext private material.
- Native code signs the structured `xallet-pairing-v2` claim directly. It
  refuses claims whose node ID, public key, node kind, peer role, parent, placement, or platform do not
  match the current device.
- Non-secret host, entity, cursor, and pairing-time metadata is kept in native
  platform preferences so pairing survives React Native reloads.

Clearing the local pairing metadata does not revoke the paired node at its
host. Host-side node revocation remains a separate control-plane action.

## Shared protocol

The wire boundary is versioned independently of any UI or native bridge.
Version 1 envelopes are defined in
`protocol/link/v1/envelope.schema.json`.

Every implementation must preserve:

- stable peer IDs and explicit `peerRole=link`;
- protocol version negotiation;
- unique message and idempotency IDs;
- capability-oriented commands and events;
- timestamps in RFC 3339 format;
- opaque payloads validated by the capability that owns them.

Native capability producers use the versioned `XalletCapabilityEvent` contract
defined in `@xallet/runtime` and
`protocol/link/v1/capability-event.schema.json`. Events are immutable and carry
a stable event ID, idempotency key, capability, kind, source, creation and
receipt timestamps, and an opaque capability-owned payload. Inbox
acknowledgement is local processing state and is not part of the event.

The native inbox persists events before notifying React Native. Android stores
inbox metadata in Link Engine preferences and copies shared attachments into
application-owned files. iOS stores inbox metadata in App Group defaults and
Share Extension attachments in the shared App Group container. Reading an
event does not remove it; React Native must explicitly acknowledge handled
event IDs.

The keyboard capability is deliberately explicit-action only. Ordinary key
presses are committed directly to the active text field and are never written
to Xallet storage. A `device.keyboard` event is created only when the user taps
**Save selection**, at which point the currently selected text is stored as a
`keyboard.selection.saved` event. The iOS keyboard requests Full Access only
because Apple requires it for writing to an App Group container; the keyboard
does not perform network requests.

Installable keyboard behavior is a mobile-only concern. A
`XalletMobileExtension` is declarative data managed by the React Native
application, not executable code and not a backend service. Installation,
enablement, and removal update a durable mobile registry and regenerate a
sanitized keyboard projection in SharedPreferences on Android or App Group
defaults on iOS. The keyboard projection contains action labels and built-in
handler configuration, but no credentials.

Version 1 keyboard handlers are:

- `transform` for offline uppercase, lowercase, and title-case replacement;
- `template` for inserting static user-visible text;
- `app-intent` for writing a capability event and handing sensitive work back
  to the containing Xallet application;
- `prompt`, reserved in the manifest contract but excluded from the keyboard
  projection until mobile credential sharing and network disclosure are
  explicitly implemented.

An app intent is persisted as `keyboard.app-intent.requested`. Wallet signing,
payments, account mutation, and other privileged actions must not execute
inside the keyboard process.

TypeScript models live in `@xallet/runtime`. Swift, Kotlin, and Go models
should be generated from or tested against the same protocol fixtures as the
wire protocol grows.

The React Native-to-native bridge is not itself the wire protocol. It is a
local typed facade whose operations map to native capabilities. Protocol
envelopes are used when a Link peer communicates with another Xallet peer.

The mobile runtime can probe a development or deployed host at startup when
`EXPO_PUBLIC_XALLET_HOST_URL` is configured. Host URLs and pairing choices must
remain user-configurable for real devices; emulator loopback addresses are not
product defaults.

## UI sharing boundary

iOS and Android share the React Native UI. Desktop and browser extensions share
domain terminology, protocol types, state machines, API clients, design tokens,
and icons, but they may retain React DOM renderers suited to their surfaces.

Platform extensions remain platform appropriate:

- Safari WebExtension UI remains HTML/TypeScript;
- iOS share and notification extensions use minimal native UI where required;
- Android share targets and background services use Kotlin;
- all of them exchange link events through the native engine or shared
  platform storage.

## Module layout

```text
pkg/frontend/apps/native-mobile-application/
  services/
    mobile-link-client.ts       app composition for the portable Link peer
    link-engine.ts              Expo native Link facade
    mobile-extensions.ts        app adapter for extension registry/projection
    nearby-host.ts              Expo nearby-host adapter

pkg/frontend/libs/link-sdk/    portable Link peer and host transport
pkg/frontend/libs/mobile-extension-sdk/
                               mobile extension contracts and keyboard projection
pkg/frontend/libs/browser-passport-sdk/
                               portable Browser Passport workflow
pkg/frontend/libs/nearby-sdk/ portable Nearby link and file-list protocol
pkg/frontend/libs/mobile-native-adapter/
                               Expo Link and Nearby native module entrypoints

pkg/frontend/exts/
  ios-share-extension/          native share-sheet app-extension Swift sources
  ios-keyboard-extension/       native keyboard app-extension Swift sources
  browser-extension/            the Xallet browser Link peer (web)

lib/runtime-js/
  src/types.ts                  shared TypeScript protocol models

protocol/link/v1/
  envelope.schema.json          language-neutral wire envelope
```

Native iOS app-extension sources live in `pkg/frontend/exts/` so they can be built
and tested independently of the mobile app; the Expo config plugin
(`plugins/with-xallet-share-extension.js`) imports them into the generated
Xcode project at prebuild time. The declarative mobile extension/keyboard
contracts live in `pkg/frontend/libs/mobile-extension-sdk/`. Host transport and
Link state logic live in the portable Link package; the app keeps composition
and UI-facing facades.


Capability-specific native modules may remain separate internally. Application
code must access them through service facades so they can later be composed
behind the link engine without changing screens.

## Delivery sequence

1. Establish the versioned envelope and native lifecycle boundary.
2. Move stable mobile node identity behind the native engine.
3. Adapt the existing Android nearby server as a link capability. Implemented.
4. Implement the corresponding Swift nearby capability. Implemented with an
   iOS Network.framework listener, direct file streams, approval, quotas, and
   client-owned inbox storage.
5. Add engine events and durable native queues. Implemented with lifecycle
   events, the shared `XalletCapabilityEvent` contract, native inbox
   persistence, explicit acknowledgement, and foreground replay.
6. Add pairing, signed node identity, secure storage, and host transport.
   Implemented with native Ed25519 signing, Keychain/Keystore-backed identity,
   durable native pairing metadata, typed host transport, and the shared Link
   screen. Host-side revocation and signed sync requests remain future
   hardening.
7. Add share, notification, Safari, and Android intent integrations. Android
   share intents and the iOS Share Extension are implemented on the capability
   inbox foundation. The first iOS-only Browser Passport import slice is in
   progress using BrowserKit; notification actions and broader Safari
   integration remain.
8. Add the shared Incoming screen. Implemented for inbox inspection and
   acknowledgement on iOS and Android.
9. Add keyboard capabilities. Implemented as Android and iOS custom keyboards
   with normal local text entry, explicit selection capture, platform setup
   links, and no passive keystroke persistence.
10. Add cross-language protocol fixtures and compatibility tests.

The iOS-first Browser Passport delivery sequence, privacy boundary, and future
Android discovery work are tracked in `doc/plans/mobile-browser-passport.md`.

## Constraints

- Expo Go is not a supported runtime for native link capabilities. Use an Expo
  development build or native Xcode/Gradle build.
- Generated native projects are build artifacts only until Xallet deliberately
  starts maintaining them as source.
- A capability must report itself as unavailable until its native
  implementation is operational; platform parity must not be simulated.
- Secrets, private keys, and durable session material must not be persisted in
  React Native storage.
