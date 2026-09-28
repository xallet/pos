# OCI Manager Package

`xallet.io/oci-manager` exposes Docker, Podman, and Apple Container operations
behind the `xallet.oci.v1` contract. The provider-side command mechanics are
shared through the public `github.com/xallet/xallet/sdk/ociruntime` SDK; `xalletd` owns desired state,
placement, Container and Worker identity, authorization, and audit.

The Package receives only provider-neutral lifecycle intent. In addition to
Container create/start/stop/remove/log/inspect, it owns network and volume
attachment, exec/stats, event and prune commands, registry login, and managed
or observed resource listing. Secret values stay in the Package process
environment; the wire payload carries secret names only, and registry
passwords are passed to the engine through stdin. The registry launcher serves
this contract over persistent local IPC, allowing one Manager process to own
the Container lifecycle. The Package does not open
the Xallet database or import `github.com/xallet/xallet/internal/runtime`.

The `probe` operation returns typed Docker, Podman, or Apple Container engine
health, version, platform, capabilities, and limitations. This keeps engine
discovery inside the selected Manager Package; `xalletd` receives only the
normalized observation used for Computer inventory and placement. The shared
health and capability parsing lives in the public `github.com/xallet/xallet/sdk/ociprobe` SDK,
while lifecycle command construction lives in the public
`github.com/xallet/xallet/sdk/ociruntime` SDK and is executed by this Manager Package.
