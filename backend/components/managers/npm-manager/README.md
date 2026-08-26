# npm Manager Package

`xallet.io/npm-manager` is a standalone Manager Package that owns npm's
native package actions. It uses the shared installer protocol and public
Installer Probe SDK, but is selected independently through the scoped
`package.install.action.npm` capability.

The Package process keeps npm command construction and native output inside its
own boundary. `xalletd` sends typed intent over the configured Package
transport and retains approval, audit, and final state.
