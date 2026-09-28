# Interaction Engine Organizer Package

`xallet.io/interaction-engine-organizer` is the scoped Organizer Package for
provider interaction-engine transport. It owns HTTP request construction,
bearer authentication, provider response parsing, WebRTC signaling forwarding,
and provider-native error status.

xalletd sends only the typed `xallet.interaction.v1` intent over the Package
boundary. Provider tokens stay in the Package process environment. The Package
is persistent and is normally reached through IPC; the runtime's direct client
is retained only for an unconfigured development composition.
