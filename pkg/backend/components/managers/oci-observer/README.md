# OCI Observer Manager Package

`xallet.io/oci-observer` observes Docker, Podman, and Apple Container as
Manager Packages that create Containers and provide container-building
capabilities. It reports normalized identity and availability only; the
selected OCI Manager Package owns engine health and capability parsing through
the public `github.com/xallet/xallet/sdk/ociprobe` SDK, which is also used by xalletd's
unconfigured development fallback.
