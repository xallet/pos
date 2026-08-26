# Swift Builder Package

`xallet.io/swift-builder` is the standalone Builder Package for observing the
Swift toolchain on the local Computer. It reuses the shared version-probe
mechanics while owning the Swift-specific candidate and the scoped
`builder.observe.swift` capability.

The Package communicates with `xalletd` through the public plugin protocol over
IPC (or stdio as a direct development fallback).
