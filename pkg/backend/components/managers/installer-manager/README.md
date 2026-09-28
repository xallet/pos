# Installer Manager Package

`xallet.io/installer-manager` owns native package-manager actions for
Homebrew, MacPorts, apt, DNF, Pacman, Snap, Flatpak, Nix, APK, WinGet,
Chocolatey, Scoop, npm, pnpm, Yarn, pip, Cargo, RubyGems, and Composer,
alongside explicitly approved local install recipes and Builder
installation-recipe discovery. The kernel sends package intent
through `xallet.installer.v1` and retains approval, audit, and desired state;
it does not construct native installer commands when this Package is selected.

Nix installation inventory uses `nix profile list --json`; store paths remain
inside the Package and are not returned as installation metadata.

The Package returns only typed verification and installation summaries. Native
command output and host executable paths remain inside the Package process.
Native manager selection and command construction are supplied by the public
`github.com/xallet/xallet/sdk/installerprobe` SDK.
