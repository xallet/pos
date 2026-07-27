# Mobile Link Architecture

Status: Accepted

## Decision

Xallet mobile uses React Native for the shared iOS and Android application UI.
Platform-native link engines written in Swift and Kotlin own device capabilities
and communicate with Xallet hosts through a versioned, language-neutral
protocol.

The mobile application is a `link` node. It is not a durable `host` for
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

Mobile link nodes use Ed25519 identities compatible with the xalletd pairing
claim contract. React Native receives only the node ID, raw public key encoded
as unpadded base64url, creation time, and storage description.

- iOS stores the 32-byte Ed25519 private seed and identity metadata in
  Keychain using `AfterFirstUnlockThisDeviceOnly`.
- Android generates a 32-byte Ed25519 seed, encrypts it with AES-GCM, and
  stores the non-exportable AES wrapping key in Android Keystore. This keeps
  Ed25519 available below API 33 without persisting plaintext private material.
- Native code signs the structured `xallet-pairing-v1` claim directly. It
  refuses claims whose node ID, public key, role, placement, or platform do not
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

- stable node IDs and explicit `role=link`;
- protocol version negotiation;
- unique message and idempotency IDs;
- capability-oriented commands and events;
- timestamps in RFC 3339 format;
- opaque payloads validated by the capability that owns them.

TypeScript models live in `@xallet/runtime-core`. Swift, Kotlin, and Go models
should be generated from or tested against the same protocol fixtures as the
wire protocol grows.

The React Native-to-native bridge is not itself the wire protocol. It is a
local typed facade whose operations map to native capabilities. Protocol
envelopes are used when a link node communicates with another Xallet node.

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
frontend/apps/native-mobile-application/
  modules/
    xallet-link-engine/       stable Swift/Kotlin lifecycle boundary
    xallet-nearby-server/     Android nearby-host capability
  services/
    link-engine.ts            React Native facade
    host-transport.ts         typed xalletd discovery, pairing, and sync client
    mobile-link-runtime.ts    application lifecycle coordinator
    mobile-pairing.ts         signed link-node pairing workflow
    nearby-host.ts            nearby capability adapter

frontend/libs/runtime-core/
  src/types.ts                shared TypeScript protocol models

protocol/link/v1/
  envelope.schema.json        language-neutral wire envelope
```

Capability-specific native modules may remain separate internally. Application
code must access them through service facades so they can later be composed
behind the link engine without changing screens.

## Delivery sequence

1. Establish the versioned envelope and native lifecycle boundary.
2. Move stable mobile node identity behind the native engine.
3. Adapt the existing Android nearby server as a link capability.
4. Implement the corresponding Swift nearby capability.
5. Add engine events and durable native queues. Engine and application
   lifecycle events are implemented; durable native queues remain.
6. Add pairing, signed node identity, secure storage, and host transport.
   Implemented with native Ed25519 signing, Keychain/Keystore-backed identity,
   durable native pairing metadata, typed host transport, and the shared Link
   screen. Host-side revocation and signed sync requests remain future
   hardening.
7. Add share, notification, Safari, and Android intent integrations.
8. Add cross-language protocol fixtures and compatibility tests.

## Constraints

- Expo Go is not a supported runtime for native link capabilities. Use an Expo
  development build or native Xcode/Gradle build.
- Generated native projects are build artifacts only until Xallet deliberately
  starts maintaining them as source.
- A capability must report itself as unavailable until its native
  implementation is operational; platform parity must not be simulated.
- Secrets, private keys, and durable session material must not be persisted in
  React Native storage.
