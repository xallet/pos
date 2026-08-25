# OCI runtime SDK

`ociruntime` is the shared provider adapter for Docker, Podman, and Apple
Container. It translates typed `xallet.oci.v1` requests into engine commands
and projects native output back into typed responses.

The OCI Manager Package is the normal composed owner of these operations.
`xalletd` uses the same SDK only as an explicitly unconfigured development
fallback. Container identity, desired state, placement, authorization, and
audit remain kernel responsibilities.
