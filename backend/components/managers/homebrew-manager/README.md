# Homebrew Manager Package

`xallet.io/homebrew-manager` is a standalone Manager Package that owns
Homebrew's native package actions. It reuses the shared installer protocol and
public Installer Probe SDK, but is selected independently through the scoped
`package.install.action.homebrew` capability.

The Package process keeps Homebrew command construction and native output
inside its own boundary. `xalletd` sends typed intent over the configured
Package transport and retains approval, audit, and final state.
