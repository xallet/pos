# Shell Organizer Package

The Shell Organizer owns host command probes used by declared Worker health
checks. It is an Organizer because it coordinates an operating-system shell
capability; it is not the Worker that the command describes.

The Package receives a typed `xallet.shell.v1` probe over the Xallet Package
process boundary. The host supplies the working directory and environment,
while command execution and native output remain inside this Package. Only a
boolean health result and a generic message cross back to `xalletd`.

The runtime may use its in-process command runner only when no explicit runtime
composition has been selected. An explicit composition without this Package
removes shell command health probing. The shared bounded execution mechanics
live in the public `backend/sdk/shellprobe` SDK, which is also used by xalletd's
unconfigured development fallback.
