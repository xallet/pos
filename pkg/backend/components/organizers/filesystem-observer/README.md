# Xallet Filesystem Observer Organizer Package

`xallet.io/filesystem-observer` owns host and OCI directory usage probes. It
receives a private path through the Package boundary and returns only used
bytes, availability, and observation time through `xallet.filesystem.v1`.

The kernel retains disk identity, placement, lifecycle, and public graph state.
Direct platform filesystem calls remain available only as the development
fallback when no explicit composition is configured.
