# Xallet Components

Each directory under `pkg/backend/components/` is an independently scoped Xallet
Package implementation. A component owns one capability or active task and
its local implementation, tests, protocol use, and operational notes. The
registry Package definition is declarative and does not imply a unique binary:
multiple Package manifests may select the same reusable driver process and
provide different `config` values.

The driver is the implementation boundary; the Package is the product and
graph identity. Drivers communicate with xalletd through the versioned
Package protocol and must not reach into the kernel database or another
component's private implementation. See
[Declarative Package Composition](../../doc/declarative-package-model.md) for
the manifest and build contract.

Components are grouped by Package role:

- `organizers/` coordinate environments such as shells, webviews, displays,
  and virtualizers.
- `managers/` control software such as browsers, installers, package managers,
  and container managers.
- `builders/` provide language runtimes and execution engines.
- `workers/` perform active tasks, such as provider adapters or database
  migrations.

`organizers/host-broker` owns the `xallet.host.v1` native capability boundary.
For process spawning it inspects the exact executable intent with
platform-specific rules and returns a short-lived identity-bound permit. The
bundled Process and Script Workers verify that permit immediately before
execution; environment values and credentials never enter the permit.

The first extracted Builder Package is
`builders/toolchain-observer`. It observes the local interpreter/compiler
surface and reports normalized Package facts over `xallet.builder.v1` inside
the normal Package invocation. Registry-declared service Builder candidates
cross that same typed boundary; version probing stays in the Builder Package.
Each result carries its explicit `builder` role and source kind, and the
default candidate catalog covers common interpreters, runtimes, compilers, and
language toolchains.

`organizers/shell-probe` is the reusable driver selected by the
`xallet.io/shell-organizer` Package. It owns declared command health probes
through the typed `xallet.shell.v1` contract. The runtime sends the working
directory and command intent through the Package boundary; native command
output stays inside the Organizer. Its bounded execution mechanics are
shared through the public `github.com/xallet/xallet/sdk/shellprobe` SDK.

The generic Package Observer Organizer uses the reusable
`organizers/software-probe` driver selected by
registry-defined Package Observer Packages. Each Package manifest supplies
candidate identity, paths, roles, capabilities, related Packages, and
relationships. Multiple definitions can share the driver, and the driver
returns normalized facts without exposing local application paths; the kernel
contains no software-family catalog or mapping.

`managers/installer-observer` observes installer Managers, installed software,
and `provides` relationships without exposing raw installer output.
Its native executable discovery and package-list parsing are supplied by the
public `github.com/xallet/xallet/sdk/installerprobe` SDK, which is also used by the
unconfigured runtime fallback. The same Manager boundary observes language
package-manager Packages such as npm, pnpm, Yarn, pip, Cargo, RubyGems, and
Composer; `Kind` distinguishes those from operating-system installers.

`managers/installer-manager` owns approved package installation, removal,
upgrade, verification, listing, and Builder recipe discovery through
`xallet.installer.v1`; the runtime reports package actions as unavailable when
the action Package is not selected. Native manager selection, command
construction, and the development recipe catalogue are shared through the
public `github.com/xallet/xallet/sdk/installerprobe` SDK; a native command adapter can still be
injected explicitly for local development tests.

`managers/oci-observer` observes OCI Container Managers and their container
building capabilities. The selected `managers/oci-manager` owns typed engine
health and inventory probes through `xallet.oci.v1`; the runtime receives only
normalized facts for the Computer graph and placement. The shared engine
parsing lives in the public `github.com/xallet/xallet/sdk/ociprobe` SDK.

`managers/environment-activator` is the reusable action boundary for installed
Manager Packages whose runtime service is not ready. Registry definitions own
the provider-specific detect, readiness, and activation commands. The driver
returns a bounded `xallet.package.activation.v1` plan; the kernel performs
capability resolution and approval, and `organizers/host-broker` binds a
short-lived permit to that exact process before apply. The driver never exposes
native output or paths and does not stop independently started providers.

`organizers/virtualizer-observer` observes virtualizers as Organizer Packages
that provide guest Computer capabilities; lifecycle actions remain in the
independently scoped `organizers/virtualizer-organizer` Package. The
action Package executes declared lifecycle commands through
`xallet.virtualizer.v1`, including typed VM disk and snapshot mechanics; the
typed local machine start/stop/status boundary, and native qemu-img mechanics.
The Package retains QEMU and Apple Virtualization.framework handles; the
runtime receives only the machine identity and lifecycle projection.
Native virtualizer discovery is shared through the public
`github.com/xallet/xallet/sdk/virtualizerprobe` SDK.

`organizers/process-observer` owns native host process observation and returns
only a typed process count and status through `xallet.process.v1`; the runtime
does not receive a process listing. Its bounded native probe is shared through
the public `github.com/xallet/xallet/sdk/processprobe` SDK.

`organizers/computer-observer` owns placement-safe host environment observation
and returns CPU, memory, network shape, platform, and containerization through
`xallet.computer.v1`; native files and command output remain inside the
Organizer Package. The shared mechanics live in the public
`github.com/xallet/xallet/sdk/computerprobe` SDK, which is also used by xalletd's unconfigured
development fallback.

`organizers/display-observer` owns host display readiness observation and
returns only typed platform, X11/Wayland, native-display, and recording
capability summaries through `xallet.display.v1`. Interactive display capture,
input, and recording actions remain behind the display surface boundary until
they can use a persistent Organizer transport. Its platform-specific readiness
mechanics live in the public `github.com/xallet/xallet/sdk/displayprobe` SDK, which is also used
by xalletd's unconfigured development fallback.

`organizers/display-organizer` is the persistent action Package for those
native display surfaces. It owns capture, input, recording, and permission
onboarding commands over local Package IPC while the runtime retains
authorization and surface state. Native command mechanics are shared through
the public `github.com/xallet/xallet/sdk/displayaction` SDK, with permission mappings supplied
by `github.com/xallet/xallet/sdk/permissionprobe`.

`organizers/interaction-engine-organizer` is the persistent Organizer Package
for interaction-engine provider transport. It owns provider HTTP, bearer
authentication, response parsing, event polling, and WebRTC signaling while
the runtime receives only typed interaction results.

`organizers/webview-organizer` owns browser-backed webview sessions through
the typed `xallet.webview.v1` contract. Its CDP transport, page-scene bridge,
DOM actions, screenshots, and events remain inside the Organizer Package.

`organizers/filesystem-observer` owns host and OCI directory usage probes
through `xallet.filesystem.v1`; raw paths remain inside the Organizer Package.
Its platform probe is supplied by the public `github.com/xallet/xallet/sdk/filesystemprobe`
SDK, which is also used by the unconfigured development fallback.

`organizers/network-observer` owns declared HTTP health probes through
`xallet.network.v1`; response bodies remain inside the Organizer Package. Its
bounded HTTP mechanics live in the public `github.com/xallet/xallet/sdk/networkprobe` SDK, which
is also used by xalletd's unconfigured development fallback.

`organizers/drive-mounter` owns drive-backed disk mount processes through
`xallet.drive.v1`. The kernel sends only provider-neutral drive identity,
mount intent, and named secret references; rclone/FUSE process mechanics stay
inside the persistent Organizer Package.

The provider Organizer Packages under `organizers/cloudflare`,
`organizers/kubernetes`, `organizers/terraform`, and `organizers/vercel` own
their command mappings, provider identity, observation normalization, and
secret declarations. Their `cmd` projects only select the Package handler and
start the transport; the registry selects persistent local IPC for these
action-capable Organizers so provider commands receive the Package transport
context and deadline.

`workers/script-runner` executes approved local scripts as a Worker Package and
returns bounded action results plus normalized Worker observations. Load-plan
shell tasks use this Worker when it is selected in the active composition. It
also emits typed Worker completion events; xalletd owns their durable routing.
The registry launcher serves the Worker contract over persistent local IPC so
the same Package process can be health-checked and reused for multiple actions.

`workers/process-runner` owns long-running native process Workers. It keeps the
operating-system process handle inside a persistent Worker Package and returns
only typed lifecycle state and lifecycle events to the runtime.

`workers/xpost` owns the browser-backed post workflow through the public
`xallet.webview.v1` Controller. The development `cmd/xpost` entrypoint only
parses flags, attaches the Webview Organizer, and handles an explicitly
requested screenshot artifact.

The Toolchain Observer Builder Package shares native executable lookup and
version normalization with its unconfigured runtime fallback through the
public `github.com/xallet/xallet/sdk/toolchainprobe` SDK.

Components do not import another component's private implementation or reach
into the kernel database. They communicate with the kernel through the
versioned contracts in `pkg/backend/protocol/` and the local or remote transports
in `pkg/backend/transport/`. Persistent IPC handlers receive the transport context
so Package-owned native probes and actions honor kernel deadlines and
cancellation; direct stdio invocation supplies a background context for local
development.

The explicitly public Package SDKs live under `github.com/xallet/xallet/sdk/`, including the
provider command, filesystem, installer, and toolchain probe SDKs. Provider
Packages may use the relevant SDK, but SDKs must remain dependency-light and
must not acquire database or kernel dependencies.
