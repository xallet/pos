# Xallet Network Observer Organizer Package

`xallet.io/network-observer` owns declared HTTP(S) and exact TCP health
observations. It receives a typed `xallet.network.v1` request over the Package
protocol and returns only status, timing, and a bounded generic message.

The kernel retains the target identity, placement, desired state, and public
health projection. URLs, TCP addresses, response bodies, headers, and
network-client details remain inside the Organizer Package. Before either
native connection, the Package validates the exact `host.network.connect`
permit issued by the Host Broker. The shared bounded network mechanics live in
the public `github.com/xallet/xallet/sdk/networkprobe` SDK, which is also used by xalletd's
unconfigured development fallback.

Exact TCP observations cover both virtual-machine guest readiness and OCI
display-provider readiness. Display requests retain their Pocket,
`engine-provider` Item, and provider Load identity across Package admission;
an explicit composition without this Organizer fails closed instead of
dialing from `xalletd`.
