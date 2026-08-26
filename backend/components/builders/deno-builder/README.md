# Deno Builder Package

`xallet.io/deno-builder` is the standalone Builder Package for observing the
Deno runtime on the local Computer. It reuses the shared version-probe
mechanics while owning the Deno-specific candidate and the scoped
`builder.observe.deno` capability.

The Package communicates with `xalletd` through the public plugin protocol over
IPC (or stdio as a direct development fallback).
