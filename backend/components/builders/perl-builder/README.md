# Perl Builder Package

`xallet.io/perl-builder` is the standalone Builder Package for observing the
Perl interpreter on the local Computer. It reuses the shared version-probe
mechanics while owning the Perl-specific candidate and the scoped
`builder.observe.perl` capability.

The Package communicates with `xalletd` through the public plugin protocol over
IPC (or stdio as a direct development fallback).
