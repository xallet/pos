# Python Builder Package

`xallet.io/python-builder` is the standalone Builder Package for observing
Python interpreters on the local Computer. It uses the shared toolchain probe
mechanics while owning the Python-specific candidate and the scoped
`builder.observe.python` capability.

The Package communicates with `xalletd` through the public plugin protocol over
IPC (or stdio as a direct development fallback).
