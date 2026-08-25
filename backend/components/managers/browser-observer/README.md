# Browser Observer Manager Package

`xallet.io/browser-observer` observes browser applications as Manager
Packages. It reports only stable browser identity, availability, and the
`browser.runtime` capability over `xallet.plugin.v1`; local installation paths
remain inside the Package process.
The native candidate and path detection are supplied by the public
`backend/sdk/browserprobe` SDK, which is also used by the unconfigured runtime
fallback.
