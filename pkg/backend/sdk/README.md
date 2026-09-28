# Xallet SDKs

This directory contains deliberately named public SDKs shared by independent
Packages. SDKs may depend on `github.com/xallet/xallet/protocol` and
`github.com/xallet/xallet/transport`, but must not depend on
`github.com/xallet/xallet/internal`, `github.com/xallet/xallet/kernel`, another
Package's private implementation, or the kernel database.

An SDK is not a Package and is not activated in a composition. It is a stable
client/helper boundary used to keep repeated protocol mechanics out of
individual Package projects.

These helpers are the Package author side of Xallet's SDK offering. Backend
application clients and frontend/native peer SDKs serve different integration
needs through public APIs and peer contracts. See
[SDK and Extension Model](../../doc/sdk-and-extension-model.md) for the accepted
distribution direction and planned Browser Passport extraction.

## Runtime installation SDK

`runtimeinstall` owns the backend's service definitions and registration. It
renders deterministic per-user macOS `com.xallet.plist` (label `com.xallet`),
Linux `xalletd.service`, and Windows `Xallet Runtime` task definitions
with separate installation, state, and IPC roots. Rendering does not register
services, execute commands, inspect the host, or embed credentials. Windows
tasks require an explicit user ID and launch the daemon directly using startup
arguments, without a command-shell wrapper. Native Windows validation and
existing-service reconciliation remain pending.
All rendered services explicitly select platform key custody by default;
file custody requires an explicit choice. Unix definitions do not inherit the
key-provider setting from the service manager's environment.
The explicit `Publish` operation stages a synced file and links it into an
existing selected directory without replacing a destination. An identical
regular definition is reusable; different files and symlinks are rejected.
Unix destination directories writable by group or other users are rejected.
This is atomic publication, not service registration or a claim of full
power-loss durability. Filesystems lacking hard-link support fail closed.
`Register` currently supports non-root macOS users: it publishes the definition
and invokes a bounded `launchctl bootstrap` without unloading or replacing any
service. Manager failure preserves the prepared file; success does not assert
daemon health. Tests inject the command runner rather than registering a real
service on the development host.
Linux registration queries `LoadState` and `FragmentPath` first, rejects
existing or indeterminate units before writes, and enables the published
definition without `--force`. Output and execution time are bounded. This flow
is tested with a fake runner; native systemd behavior remains unverified.
The desktop's duplicate service generators and daemon bootstrap/build paths
have been removed. The backend CLI is the authoritative registration path;
clients connect to the independent installation. Service definitions point to
backend executable/registry paths, never client application resources.

Windows registration invokes system-directory Windows PowerShell without a
profile, using an encoded script and Task Scheduler's create-only API. It
requires a non-elevated session and an explicit account name or SID matching
the current user. It never updates an existing task and does not start the
new logon task immediately. Admission or registration failure leaves the
prepared definition available for inspection. Script guards and escaping are
unit-tested; native Windows execution and directory ACL protection still need
verification. No password or credential is included in the script.
The script submits the rendered XML in memory rather than rereading the
published path. Oversized encoded commands are rejected before publication.
This closes the XML file replacement window for Windows registration; it does
not pin the daemon executable or protect against a compromised current user.

Native Windows verification entrypoint: from `pkg/backend`, run
`go test ./sdk/runtimeinstall`. Windows-specific tests use native temporary
paths with a fake registration runner and invoke Windows PowerShell only to
parse the generated script. They do not evaluate that script, create a task,
or launch the daemon. Cross-compiling the test executable does not establish
that these native tests passed. Actual Task Scheduler registration, startup,
and ACL behavior require a separate disposable Windows environment.

## Interaction engine SDK

`interactionengine` contains the provider-neutral HTTP client for the
interaction-engine Organizer contract. It owns URL policy, bearer
authentication, redirect handling, request/response validation, provider error
decoding, event queries, and WebRTC signaling. The selected interaction-engine
Organizer Package remains the normal transport in a composition; xalletd uses
this SDK only for its explicitly enabled, unconfigured development fallback.
The SDK depends on `github.com/xallet/xallet/protocol/interaction` and does not
import `github.com/xallet/xallet/internal`.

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

## Secret delivery SDK

`secretdelivery` is the public client for the private
`xallet.secret-delivery.v1` transport. A persistent Package that declares the
static `XALLET_RUNTIME_SECRET_DELIVERY` reference receives its endpoint and
per-process session at startup, then resolves an exact opaque handle only when
performing its native effect. The SDK cannot enumerate host secrets, read
kernel state, or place a value in a normal Package request or response. See
[ADR 0003](../../doc/adr/0003-runtime-secret-delivery.md).

## Peer-route facade SDK

`peerroutefacade` is the public Package-side client for the private
`xallet.peer-route-facade.v1` callback. The selected Peer Route Gateway
Organizer submits one active lease ID, HTTP method, relative request URI, and
SHA-256 body digest. The kernel returns a route-scoped signature, resolved
credential-free HTTPS target, and exact `host.network.connect` permit. The SDK
cannot retrieve Node keys, route credentials, request bodies, trust records,
or arbitrary signing results. See
[ADR 0004](../../doc/adr/0004-peer-route-organizer.md).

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
