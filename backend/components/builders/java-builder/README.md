# Java Builder Package

`xallet.io/java-builder` is the standalone Builder Package for observing the
Java runtime and Java compiler on the local Computer. It reuses the shared
version-probe mechanics while owning the Java-family candidates and the
scoped `builder.observe.java` capability.

The Package communicates with `xalletd` through the public plugin protocol over
IPC (or stdio as a direct development fallback).
