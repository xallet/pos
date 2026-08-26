# Bun Builder Package

`xallet.io/bun-builder` is the standalone Builder Package for observing the
Bun runtime on the local Computer. It reuses the shared version-probe
mechanics while owning the Bun-specific candidate and the scoped
`builder.observe.bun` capability.

The Package communicates with `xalletd` through the public plugin protocol over
IPC (or stdio as a direct development fallback).
