# Node Builder Package

`xallet.io/node-builder` is the standalone Builder Package for observing the
Node.js runtime on the local Computer. It reuses the shared toolchain probe
mechanics while owning the Node-specific candidate and the scoped
`builder.observe.node` capability.

The Package communicates with `xalletd` through the public plugin protocol over
IPC (or stdio as a direct development fallback).
