# Extension-First Roadmap

Xallet distributes backend and frontend/native SDKs, extension libraries, and
binaries for other applications to incorporate. An integrating app can enroll
as a Link peer with its own identity and granted capabilities. Existing Xallet
apps are reference consumers; `xalletd` owns the Host Node's Main-peer runtime.
See [SDK and Extension Model](sdk-and-extension-model.md) for the distribution
boundary and the Browser Passport extraction plan.

The browser extension is one Link integration. It connects browser accounts
and page context into the Entity graph, then lets the user decide what account
data or policy findings can be routed elsewhere. The browser-specific targets
below remain integration surfaces within that broader direction.

## Targets

- Chromium extension: Chrome, Edge, Brave, Arc, and other Chromium browsers through the default WXT Chrome build.
- Firefox extension: Firefox WebExtension build.
- Safari extension: Safari WebExtension build, then package through Apple's Safari app extension flow for macOS and iOS distribution.
- iOS app: mobile `link` node for share-sheet actions, Safari extension surfaces,
  approval prompts, notification interactions, and device presence.
- Standalone mode: each core spoke should work without the hub when browser platform limits make cross-extension discovery unavailable.
- Hub mode: when the Xallet Hub is available, spokes register capabilities, state, and UI entrypoints through `@xallet/browser-ext-sdk`.

## First Product Loop

The first browser wallet loop is a browser-local site and policy index:

1. Watch completed navigations.
2. Build a local index of visited site origins.
3. Detect likely privacy, terms, cookie, and legal policy links on the page.
4. Store visit counts, last visited time, and discovered policy links locally.
5. Surface the index in the spoke UI and the hub registry.
6. Add explicit export/share flows later so users decide what leaves the device.

This keeps browsing history private by default while still making it possible to
generate shareable links from a chosen subset of the index.

## Share-Link Direction

Share links should not expose raw browsing history by default. The expected flow is:

- User selects a site, collection, or policy finding.
- Xallet generates a compact share payload with policy URL, detected metadata, and optional notes.
- Cloud-hosted share pages can be added as route destinations later.
- Signed or expiring links should be preferred for anything account-specific.

## Safari Notes

Safari on iPhone should be treated as a stricter target than desktop Chromium:

- Avoid assuming cross-extension discovery is available.
- Keep policy indexing in one extension package that can run standalone.
- Prefer `storage`, `tabs`, `activeTab`, and page-script injection paths that can degrade cleanly.
- Keep background behavior lightweight because mobile Safari extension lifetimes are constrained.
- Treat the iOS app as a `link` node for now, not as the durable host for grants,
  route policy, workload supervision, or long-running sync.
