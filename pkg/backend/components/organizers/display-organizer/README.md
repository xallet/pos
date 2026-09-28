# Xallet Display Organizer Package

`xallet.io/display-organizer` owns interactive native display mechanics. It
serves the `xallet.display.v1` actions over persistent Package IPC: surface
open/close, capture, input, recording, and permission onboarding. The kernel
retains grants, surface identity, and artifact metadata; native commands and
OS settings navigation stay in this Package.

The platform-specific permission-settings mapping is shared through the public
`permissionprobe` SDK. This keeps the Organizer and the development fallback
on the same native action contract without moving authorization into the SDK.

Capture, input, recording, and desktop-session mechanics are likewise shared
through the public `displayaction` SDK; this Package still owns the interactive
surface sessions and their lifecycle state.
