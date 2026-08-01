# Mobile Browser Passport Plan

Status: In progress

## Product boundary

Browser Passport is a Mobile capability. The first implementation supports
iOS only and uses Apple's BrowserKit framework. Android remains explicitly
unsupported until a separate platform design is accepted.

The iOS application remains a `role=link`, `placement=device` node. Browser
Passport does not turn the phone into an always-on Xallet host and does not
move browser data to `xalletd` without an explicit user grant.

BrowserKit transfers browser-owned page history, bookmarks, reading-list
items, and browser-extension metadata through a system-provided consent sheet.
It does not provide cookies, authenticated browser sessions, passwords, or
extension settings. Xallet must not imply that those items are part of a
passport transfer.

## Target flow

```text
Person starts import in Mobile
            |
            v
Apple BrowserKit transfer sheet
            |
            v
iOS relaunches Xallet with a one-time import activity token
            |
            v
Swift streams and normalizes BrowserKit records
            |
            v
Encrypted App Group Browser Passport store
            |
            +--> React Native review and profile assignment
            |
            +--> capability inbox summary and audit event
            |
            `--> explicit future grant to a paired Xallet host
```

## Capability contract

The native link engine advertises the following capability only when built
with an SDK that contains BrowserKit and running on iOS 18.4 or later:

- `device.browser-passport`

Browser Passport uses `device.browser-passport` capability events with kinds
such as:

- `browser-passport.import.completed`
- `browser-passport.import.failed`
- `browser-passport.export.completed` (future)

Normalized records use one of four kinds: `bookmark`, `history`,
`reading-list`, or `extension`. Each record keeps source-browser identity,
import time, and only the fields BrowserKit supplies for that kind.

## Delivery slices

### 0. Browser eligibility prerequisite

- Build the minimum WebKit browser experience Apple requires: an address/search
  field, direct HTTP and HTTPS navigation, expected content rendering, and
  incoming HTTP/HTTPS URL handling.
- Request Apple's managed `com.apple.developer.web-browser` entitlement for the
  iOS bundle identifier.
- Register HTTP and HTTPS document URL schemes only when Xallet can fulfill
  them as a browser.
- Keep the Browser Passport import button disabled until the browser
  experience and managed entitlement are both configured. BrowserKit being
  present on the OS is necessary but not sufficient.

Implementation state: the in-app WebKit workspace, address/search field,
direct navigation, and incoming-URL handoff are implemented. Managed browser
registration remains disabled pending entitlement approval; the HTTP/HTTPS URL
scheme declarations and Browser Passport feature flag must be enabled together
after approval.

### 1. iOS import foundation

- Add BrowserKit availability detection behind compile-time and iOS-version
  guards so existing iOS 15.1 builds continue to compile.
- Register the BrowserKit import continuation activity.
- Present Apple's import sheet from a user action.
- Receive the one-time activity token after the system relaunches Xallet.
- Normalize the BrowserKit async stream into an encrypted, device-only store.
- Emit one durable capability-inbox summary after an import completes or
  fails.
- Add a Mobile Browser Passport screen with availability, counts, import
  progress, and recent-record previews.

### 2. Review and organization

- Add per-import sessions instead of one merged passport view.
- Let the person inspect and remove records before keeping an import.
- Assign records to wallet-owned profiles such as Work, Finance, Creator, and
  Personal.
- Add local search, filters, duplicate handling, and retention controls.

### 3. Bidirectional portability

- Register and handle BrowserKit export activities.
- Export selected passport records back through BrowserKit.
- Preserve bookmark folder ancestry and history redirect metadata.
- Map imported extension metadata to Safari extensions, Xallet Hub spokes, or
  mobile Xallet extensions without claiming to copy executable extensions.

### 4. Granted Xallet continuity

- Define signed, chunked browser-passport envelopes in the link protocol.
- Add an explicit grant for sending selected records to a paired host.
- Add cursor-based delivery, idempotency, revocation, and audit records.
- Keep the encrypted iOS store authoritative until host persistence for the
  selected profile is deliberately enabled.

### 5. Browser workspace

- Add an optional WebKit browser surface that creates Xallet-owned history,
  bookmarks, and reading-list records.
- Build private local search and continuation across granted Xallet nodes.
- Evaluate default-browser status separately from Browser Passport.
- Do not pursue BrowserEngineKit or an alternative browser engine without a
  separate entitlement, distribution, security, and maintenance decision.

### 6. Android discovery

- Research browser portability APIs and installed-browser interoperability on
  supported Android versions.
- Define an Android-native flow that preserves the same normalized record
  contract without pretending platform parity where none exists.
- Keep Android UI in an honest `unsupported` state until that implementation
  is operational.

## Security and privacy requirements

- Initiation is always an explicit person action through Apple's system sheet.
- Browser records are encrypted at rest with a device-only Keychain key.
- React Native receives normalized records, never encryption keys or raw
  BrowserKit tokens.
- Import tokens are used only by native code and are never persisted.
- No browser data leaves the device without a separate, reviewable grant.
- Clearing a local passport must be a distinct action from revoking a paired
  node or deleting host-side data.

## Verification gates

- TypeScript lint and type checking for the Mobile workspace.
- Existing iOS builds compile when BrowserKit is absent from the installed SDK.
- BrowserKit-enabled compilation with an iOS 18.4-or-later SDK.
- Real-device import from at least Safari and one third-party participating
  browser.
- Relaunch/activity handling works from cold and warm app states.
- Imported records remain readable after restart and unreadable without the
  device-only Keychain key.
- Android and Expo Go show unsupported UI and never advertise the capability.
- A build without the managed default-browser entitlement does not present the
  BrowserKit sheet or advertise `device.browser-passport`.
