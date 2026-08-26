# GCC Builder Package

`xallet.io/gcc-builder` is the standalone Builder Package for observing GCC on
the local Computer. It reuses the shared version-probe mechanics while owning
the GCC-specific candidate and the scoped `builder.observe.gcc` capability.

The Package communicates with `xalletd` through the public plugin protocol over
IPC (or stdio as a direct development fallback).
