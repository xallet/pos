# Installer Manager Package

`xallet.io/installer-manager` owns native package-manager actions for
Homebrew, apt, DNF, Pacman, WinGet, Chocolatey, explicitly approved local
install recipes, and Builder installation-recipe discovery. The kernel sends
package intent through `xallet.installer.v1` and retains approval, audit, and
desired state; it does not construct native installer commands when this
Package is selected.

The Package returns only typed verification and installation summaries. Native
command output and host executable paths remain inside the Package process.
Native manager selection and command construction are supplied by the public
`backend/sdk/installerprobe` SDK.
