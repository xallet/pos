# Environment Activator Manager

This reusable Manager Package makes an already-installed execution provider
ready for a Pocket. Registry definitions own detection, readiness, and start
commands. The Package returns a bounded `xallet.package.activation.v1` plan;
`xalletd` and the Host Broker must authorize that exact process before apply.

Native command output and paths never enter the Computer graph or public API.
The initial driver only activates providers; it does not stop a provider that
may have been running independently of Xallet.
