# Xallet Network Observer Organizer Package

`xallet.io/network-observer` owns declared HTTP health observations. It
receives a typed `xallet.network.v1` request over the Package protocol and
returns only status, timing, and a bounded generic message.

The kernel retains the target identity, placement, desired state, and public
health projection. URLs, response bodies, headers, and network-client details
remain inside the Organizer Package. The shared bounded HTTP mechanics live in
the public `backend/sdk/networkprobe` SDK, which is also used by xalletd's
unconfigured development fallback.
