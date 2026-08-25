# Installer Observer Manager Package

`xallet.io/installer-observer` observes local installer Managers and the
installed software they report. It returns normalized Manager Packages,
installation records, and `provides` relationships through `xallet.plugin.v1`.
Raw installer output and local executable paths remain inside the Package.
The native probing implementation is shared through the public
`backend/sdk/installerprobe` boundary; xalletd uses that same SDK only for its
explicitly unconfigured development fallback.
The native probing implementation is shared through the public
`backend/sdk/installerprobe` boundary; xalletd uses that same SDK only for its
explicitly unconfigured development fallback.
