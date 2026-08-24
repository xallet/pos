# Display Runtime Expansion

The canonical checklist for unfinished implementation work is
[`display-runtime-backlog.md`](display-runtime-backlog.md). Update that backlog
as work starts and completes so planned capabilities do not disappear from the
roadmap.

## Goal

Xallet provides and governs display environments. A display environment may
be a physical host desktop, a virtual X11 or Wayland compositor, or a desktop
inside a virtual machine. Xallet owns placement, lifecycle, isolation,
transport, input routing, media, capture, grants, and audit.

Xallet owns the target processes that render into those environments,
including Chromium, WebKit, Gecko, SpiderMonkey, Unity, Unreal, and native
applications. Their images, commands, environment, volumes, endpoints, and
health checks come from registry workloads rather than Xallet core.

Interaction providers such as Jangolova connect Playwright, Puppeteer,
WebDriver, Safari MCP, Unity, Unreal, web, or native semantic adapters to those
caller-owned targets. Xallet passes typed target endpoints or handles; it does
not ask the provider to launch the target or consume the display surface.

## Runtime model

### Xallet nomenclature

Display is a **Pocket domain**, not a fourth category of service. Registry
services describe the implementation that a Pocket selects; they do not become
organizers merely because they participate in a display session.

| Display concern | Xallet representation |
| --- | --- |
| OCI compositor, target app/browser, interaction provider, VNC/WebRTC gateway, long-running recorder | a service-backed **Container Item** that materializes a **Load**; a host process implementation uses a **Package Item** instead |
| Host prerequisites such as X11/Wayland packages, PipeWire/PulseAudio, native OS permissions, or a host display engine | a Computer **Manager** selected by an approval-gated Organizer; its verified outcome is reported in Organizer State, not as a Load |
| Guest desktop | a **Virtualizer Item** that materializes a Virtualizer Load |
| Terraform, Kubernetes, or another external desired-state controller for a display environment | an **Organizer Item** with approval and durable organizer state |
| Surface, viewer session, grants, input, capture, recordings | Xallet control-plane resources attached to the Pocket and its Loads |

The standard local OCI session has no organizer: its surface, target, provider,
audio, and gateway are all registry-selected Container Items. Add an organizer
only when Xallet is delegating the desired state of the display environment to
an external control plane. This keeps local runtime mechanics replaceable while
Xallet continues to own the Pocket, Loads, grants, audit, and surface policy.

A surface is composed from independent packages:

| Package | Responsibility | Examples |
| --- | --- | --- |
| Placement | Where the display runs and who supervises it | host, OCI, VM |
| Compositor | The display protocol and framebuffer | native, X11/Xvfb, Wayland/Weston |
| Acceleration | Rendering device and API availability | software, EGL, OpenGL, Vulkan, Metal, DirectX |
| Monitor layout | Logical outputs and their geometry | one headless output, multi-monitor desktop |
| Transport | How a viewer reaches the surface | authenticated VNC-WebSocket, WebRTC |
| Input | Keyboard, pointer, touch, gamepad, and focus routing | VNC input, compositor virtual input, native events |
| Media | Optional audio input/output associated with the surface | PipeWire, PulseAudio, host audio |
| Capture | Audited snapshots and recordings | PNG screenshot, video artifact |

These packages are capability-driven. A request must fail clearly when the
selected host, OCI engine, or surface implementation cannot satisfy a required
capability. Optional features may be omitted, but must never be silently
reported as active.

## Placement and operating-system boundary

- **Host-native** attaches an engine to the current macOS, Windows, or Linux
  desktop. Native adapters provide OS handles and permissions without creating
  a second desktop.
- **Host-managed** runs a compositor such as Xvfb directly on a compatible
  host.
- **OCI** provides Linux display environments. X11 and headless Wayland are
  valid OCI surfaces; GPU devices can be delegated only when the selected OCI
  engine and host support them.
- **VM** provides a complete guest operating-system desktop. Full Windows and
  macOS desktops are VM or host-native surfaces, not Linux OCI surfaces.

The runtime must not describe a Linux container as a native Windows or macOS
desktop. A container may host a client or gateway for such a desktop, while a
host/VM adapter owns the actual surface.

## Security defaults

- X11, Wayland, raw VNC, audio sockets, and capture storage are
  application-private by default.
- Wayland is shared through a scoped Unix-socket volume, never published as a
  host TCP port.
- Raw passwordless VNC is permitted only on a private application network. The
  public viewer path is Xallet's authenticated gateway.
- WebRTC signaling and media require authenticated sessions, short-lived
  grants, and explicit ICE/network policy.
- Input injection, audio capture, screenshots, and recordings are separately
  grantable and auditable operations.
- GPU and host-device delegation is explicit workload data and participates in
  placement checks.

## Delivery phases

### Phase 1: generalized surface foundation

- Keep `host-native`, `host-x11`, and `oci-x11` compatible.
- Add a typed backend, monitor description, runtime handles, and advertised
  capabilities to returned surfaces.
- Add `oci-wayland` backed by headless Weston.
- Share the Wayland socket through an application-lifecycle named volume.
- Pass `WAYLAND_DISPLAY` and `XDG_RUNTIME_DIR` to target workloads.
- Reject unsupported feature combinations rather than pretending they work.

Acceptance: Xallet can plan, start, health-check, and stop both X11 and
Wayland OCI surfaces through the existing managed workload runtime.

### Phase 2: session composition

- Generalize OCI display sessions so the selected X11 or Wayland backend is
  request data rather than an X11-only assumption.
- Attach target workloads to X11 through the private application network or to
  Wayland through the scoped runtime volume.
- Connect a separate interaction-provider workload to the target through
  application-private typed endpoints or handles.
- Pin every session service to one OCI engine so application-private networks
  and named socket volumes cannot be split across incompatible runtimes.
- Allow surface implementations to move into registry workloads when more than
  the built-in X11 and Wayland backends require independent packaging.
- Add surface capability matching to workload placement.
- Add logical multi-monitor layout and report the effective layout.

Acceptance: registry-selected target workloads can render on requested X11 or
Wayland surfaces, and a separately selected provider can connect an interaction
adapter without target-specific logic in Xallet core.

### Phase 3: acceleration and media

- Add `software`, `auto`, and `required` acceleration policies.
- Discover OCI engine GPU/device capabilities and map explicit devices.
- Advertise effective EGL/OpenGL/Vulkan support after an active probe.
- Private PulseAudio socket handling and authorized target attachment are
  implemented; authenticated WebRTC and recording attachment remain.

Acceptance: required GPU/audio requests fail during planning if unavailable,
and successful surfaces report probed rather than assumed capabilities.

### Phase 4: viewing, input, and capture

- Keep authenticated VNC-WebSocket for compatibility.
- Add an authenticated WebRTC gateway for low-latency video, audio, and input.
- Normalize pointer, keyboard, touch, and gamepad events behind a surface-input
  interface.
- Add screenshot and recording APIs that return Xallet artifact references.
- Record grant, caller, surface, time, and output identity in the audit log.

Acceptance: clients can view and control an authorized surface without raw
compositor access, and captures are durable, attributable artifacts.

### Phase 5: native and VM adapters

- Add macOS, Windows, and Linux host-native surface adapters.
- Add VM-provider adapters for complete guest desktops and their lifecycle.
- Normalize VNC, RDP, SPICE, WebRTC, and native capture/input behind the same
  Xallet surface interfaces.

Acceptance: callers select capabilities and placement constraints rather than
embedding a transport or operating-system implementation.

## Current implementation status

| Capability | Status |
| --- | --- |
| Host native attachment | Implemented (environment pass-through) |
| Host-managed X11/Xvfb | Implemented |
| OCI X11/Xvfb | Implemented |
| Private raw X11 and VNC | Implemented |
| Authenticated VNC-WebSocket gateway | Implemented for OCI X11 sessions |
| OCI Wayland/Weston | Implemented and container-smoke-tested |
| Typed backend, handles, and capabilities | Implemented |
| X11/Wayland OCI session composition | Implemented |
| Target surface capability matching | Implemented |
| Target-in interaction-provider protocol | Implemented and live-tested on OCI X11 and Wayland |
| Multi-monitor | Planned |
| GPU/EGL/Vulkan delegation and probes | Implemented; real-GPU smoke pending |
| Audio | Planned |
| WebRTC | Planned |
| Screenshot and recording artifacts | Planned |
| Host-native OS adapters | Planned |
| Windows/macOS guest desktops | Planned as VM surfaces |

## Architectural invariants

1. Xallet owns surfaces, target processes, and runtime placement; target
   workloads consume surfaces.
2. Interaction-provider and target packages are selected independently from
   workload registry data, not hardcoded in display-runtime code.
3. The control plane describes capabilities and policy; runtime adapters
   perform implementation-specific work.
4. Private display protocols stay private. Published access is authenticated,
   authorized, and audited.
5. Requested and effective capabilities are distinct. Only active probes may
   promote an assumed capability to an effective capability.
6. Interaction providers receive target endpoints or handles, never surface
   environment or target-process lifecycle ownership.
