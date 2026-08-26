# Clang Builder Package

`xallet.io/clang-builder` is the standalone Builder Package for observing
Clang on the local Computer. It reuses the shared version-probe mechanics
while owning the Clang-specific candidate and the scoped
`builder.observe.clang` capability.

The Package communicates with `xalletd` through the public plugin protocol over
IPC (or stdio as a direct development fallback).
