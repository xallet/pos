# Xallet SDKs

This directory contains deliberately named public SDKs shared by independent
Packages. SDKs may depend on `backend/protocol` and `backend/transport`, but
must not depend on `backend/internal`, `backend/kernel`, another Package's
private implementation, or the kernel database.

An SDK is not a Package and is not activated in a composition. It is a stable
client/helper boundary used to keep repeated protocol mechanics out of
individual Package projects.

## Interaction engine SDK

`interactionengine` contains the provider-neutral HTTP client for the
interaction-engine Organizer contract. It owns URL policy, bearer
authentication, redirect handling, request/response validation, provider error
decoding, event queries, and WebRTC signaling. The selected interaction-engine
Organizer Package remains the normal transport in a composition; xalletd uses
this SDK only for its explicitly enabled, unconfigured development fallback.
The SDK depends on `backend/protocol/interaction` and does not import
`backend/internal`.

## Filesystem volume SDK

`filesystemvolume` contains the bounded host-local directory mechanics used by
the unconfigured development XSI fallback. The configured
`xallet.io/filesystem-organizer` Organizer Package owns the same mechanics over
the versioned filesystem IPC contract. The runtime supplies only the already-resolved private
path and keeps volume identity, lifecycle, labels, and authorization in the
kernel; engine-local volumes continue through the selected OCI Manager
Package.

## Volume archive SDK

`volumearchive` contains the safe local tar/gzip export and restore mechanics
for transferable volume snapshots, including cancellation, symlink/special-file
rejection, traversal protection, empty-destination enforcement, and archive
digests. Snapshot identity, retention, authorization, and peer transfer remain
kernel responsibilities.

## Provider adapter SDK

`provideradapter` contains the command-backed Organizer handler and the safe
Terraform/Kubernetes observation decoders used by the provider Organizer
Packages. Provider-specific command selection remains in each Organizer
Package; the SDK only supplies the shared protocol and process mechanics. Its
`HandleContext` entrypoint preserves Package transport cancellation and
request deadlines when an Organizer command runs behind persistent IPC.

## Builder Package SDK

`builderpackage` contains the shared versioned protocol handler used by the
generic and scoped Builder Packages. Each component supplies its own Package
identity, candidate set, and scoped capability; no Builder Package imports
another Builder Package's implementation.

## Installer Package SDK

`installerpackage` contains the shared versioned protocol handler used by the
generic and scoped installer Manager Packages. Each component supplies its own
Package identity and native manager scope while sharing only this SDK and the
public `installerprobe` mechanics.

`filesystemprobe` contains the small platform-specific disk-usage probe used
by the Filesystem Observer Organizer and its explicitly unconfigured
development fallback. It returns only aggregate usage and availability.


## Toolchain probe SDK

`toolchainprobe` contains the native executable lookup and version probing
shared by the Toolchain Observer Builder Package and xalletd's unconfigured
development fallback. It accepts typed Builder candidates and returns only
normalized Builder Package observations, including explicit `builder` role and
candidate source-kind metadata. Its default catalog covers common
interpreters, runtimes, compilers, and language toolchains; candidates remain
extensible through `xallet.builder.v1`.

## Package probe SDK

`packageprobe` contains generic native path/executable lookup used by the
configured Package Observer Organizer. The registry supplies candidate Package
identities, roles, capabilities, related Packages, and relationships; this SDK
does not maintain a software catalog or infer a role from a name.

## Virtualizer probe SDK

`virtualizerprobe` contains platform-specific virtualizer candidate discovery
and version probing shared by the Virtualizer Observer Organizer Package and
xalletd's unconfigured development fallback. It returns normalized Organizer
Package observations without exposing executable paths or native output.

## Process probe SDK

`processprobe` contains bounded host process-count probing shared by the
Process Observer Organizer Package and xalletd's unconfigured development
fallback. It never returns the native process listing, names, PIDs, or paths.

## Display probe SDK

`displayprobe` contains platform-specific display endpoint, native-session,
container, encoder, and capture-permission readiness checks shared by the
Display Observer Organizer Package and xalletd's unconfigured development
fallback. It returns only normalized readiness summaries; screenshots, window
data, input events, and local socket paths remain outside the observation.

## Permission probe SDK

`permissionprobe` contains the operating-system settings mappings used for
display-capture permission onboarding. The Display Organizer Package and the
unconfigured development fallback share the typed opener; authorization and
whether onboarding is allowed remain kernel responsibilities.

## Display action SDK

`displayaction` contains native capture, input, recording, and desktop-session
command mechanics shared by the Display Organizer Package and the unconfigured
development fallback. It does not own display surface identity, authorization,
or artifact state.

## Network probe SDK

`networkprobe` contains the bounded declared HTTP health-probe mechanics shared
by the Network Observer Organizer Package and xalletd's unconfigured
development fallback. It returns only status, latency, and generic messages;
response bodies do not cross the Package boundary.

## OCI probe SDK

`ociprobe` contains Docker, Podman, and Apple Container engine health and
capability parsing shared by OCI Manager Packages and xalletd's unconfigured
development fallback. It returns normalized engine facts and redacted error
categories; native command output, socket addresses, and host paths stay
inside the probing process.

## OCI runtime SDK

`ociruntime` contains the provider-side Docker, Podman, and Apple Container
command adapter shared by the OCI Manager Package and xalletd's explicitly
unconfigured development fallback. It accepts the typed `xallet.oci.v1`
request and returns the typed response; Container identity, authorization,
desired state, and Package selection remain kernel responsibilities. Secret
values are supplied separately from the request and are injected only through
the command runner environment or stdin.

## Shell probe SDK

`shellprobe` contains bounded command health-probe execution shared by the
Shell Organizer Package and xalletd's unconfigured development fallback. It
keeps command output and environment values local, returning only a typed
healthy/unhealthy result and generic failure message.

## Computer probe SDK

`computerprobe` contains placement-safe CPU quota, memory limit, network shape,
platform, and containerization observation shared by the Computer Observer
Organizer Package and xalletd's unconfigured development fallback. It returns
aggregate Computer facts without interface names, addresses, host paths, or
process details.

## Installer probe SDK

`installerprobe` contains the platform-specific executable discovery,
package-list parsing, and approved installer action construction shared by the
Installer Manager Packages and the unconfigured development fallback. It
covers Homebrew, MacPorts, APT, DNF, Pacman, Snap, Flatpak, Nix, APK,
Chocolatey, WinGet, Scoop, npm, pnpm, Yarn, pip, Cargo, RubyGems, and
Composer. It distinguishes operating-system installers from language
package-manager Managers and returns normalized observations and bounded action
errors; command paths and native command output do not cross the Package
boundary.
