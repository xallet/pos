# Kotlin Builder Package

`xallet.io/kotlin-builder` is the standalone Builder Package for observing the
Kotlin compiler and runtime toolchain on the local Computer. It reuses the
shared version-probe mechanics while owning the Kotlin-specific candidate and
the scoped `builder.observe.kotlin` capability.

The Package communicates with `xalletd` through the public plugin protocol over
IPC (or stdio as a direct development fallback).
