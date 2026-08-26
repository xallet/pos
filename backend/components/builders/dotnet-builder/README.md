# .NET Builder Package

`xallet.io/dotnet-builder` is the standalone Builder Package for observing the
.NET runtime and SDK on the local Computer. It reuses the shared version-probe
mechanics while owning the .NET-specific candidate and the scoped
`builder.observe.dotnet` capability.

The Package communicates with `xalletd` through the public plugin protocol over
IPC (or stdio as a direct development fallback).
