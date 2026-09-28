# Virtualizer Observer Organizer Package

`xallet.io/virtualizer-observer` observes virtualizers as Organizer Packages
that can create and coordinate guest Computers. It reports normalized
capabilities and availability; lifecycle actions are owned by the separately
scoped `xallet.io/virtualizer-organizer` Package.
Native candidate discovery and version probing are shared through the public
`github.com/xallet/xallet/sdk/virtualizerprobe` SDK, which is also used by the unconfigured
runtime fallback.
