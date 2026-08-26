# Ruby Builder Package

`xallet.io/ruby-builder` is the standalone Builder Package for observing the
Ruby interpreter on the local Computer. It reuses the shared version-probe
mechanics while owning the Ruby-specific candidate and the scoped
`builder.observe.ruby` capability.

The Package communicates with `xalletd` through the public plugin protocol over
IPC (or stdio as a direct development fallback).
