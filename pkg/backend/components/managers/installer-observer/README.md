# Installer Observer Manager Package

`xallet.io/installer-observer` observes local installer Managers and the
installed software they report. It returns normalized Manager Packages,
installation records, and `provides` relationships through `xallet.plugin.v1`.
The default catalog includes operating-system installers and language
package-manager Managers such as npm, pnpm, Yarn, pip, Cargo, RubyGems, and
Composer. Each observed Manager carries the explicit `manager` role and a
source kind of `installer` or `package-manager`.
Raw installer output and local executable paths remain inside the Package.
The native probing implementation is shared through the public
`github.com/xallet/xallet/sdk/installerprobe` boundary; xalletd uses that same SDK only for its
explicitly unconfigured development fallback.
Nix profile discovery uses its JSON listing mode and omits store paths from
the normalized observation.
