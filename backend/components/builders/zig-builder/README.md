# Zig Builder Package

`xallet.io/zig-builder` is the standalone Builder Package for observing the
Zig compiler on the local Computer. It reuses the shared version-probe
mechanics while owning the Zig-specific candidate and the scoped
`builder.observe.zig` capability.

The Package communicates with `xalletd` through the public plugin protocol over
IPC (or stdio as a direct development fallback).
