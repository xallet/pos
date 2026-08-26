# Browser Observer Manager Package

`xallet.io/browser-observer` observes browser applications as Manager Packages
and their identifiable bundled web engines as Builder Packages. It reports
only stable identity, availability, readiness, roles, capabilities, and the
Manager-to-Builder `hosts` relationship over `xallet.plugin.v1`; local
installation paths remain inside the Package process.
The native candidate and path detection are supplied by the public
`backend/sdk/browserprobe` SDK, which is also used by the unconfigured runtime
fallback.
