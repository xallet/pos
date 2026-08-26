# Lua Builder Package

`xallet.io/lua-builder` is the standalone Builder Package for observing the
Lua interpreter on the local Computer. It reuses the shared version-probe
mechanics while owning the Lua-specific candidate and the scoped
`builder.observe.lua` capability.

The Package communicates with `xalletd` through the public plugin protocol over
IPC (or stdio as a direct development fallback).
