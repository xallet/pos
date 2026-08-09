# Display Runtime Backlog

This is the canonical implementation checklist for unfinished Xallet display
runtime work. The architecture and completed foundation are described in
[`display-runtime-expansion.md`](display-runtime-expansion.md).

## Status conventions

- `[ ]` not started
- `[~]` in progress or partially implemented
- `[x]` implemented and verified

An item is complete only when its control-plane contract, runtime adapter,
capability reporting, tests, security behavior, and operator documentation are
all complete. Configuration alone is not evidence that a capability is
available; effective capabilities require runtime observation or an active
probe.

## Foundation already completed

- [x] Host-native attachment contract
- [x] Host-managed X11/Xvfb surface
- [x] OCI X11/Xvfb surface
- [x] OCI Wayland/wlroots surface
- [x] Typed surface backend, environment, handles, monitors, and capabilities
- [x] X11/Wayland OCI session composition
- [x] Private X11/VNC networking and authenticated VNC-WebSocket gateway
- [x] Wayland socket-volume attachment to registered target workloads
- [x] Target surface-consumption capability matching
- [x] Target-in interaction-provider protocol and session composition

## G0: target/provider integration gate

This gate precedes richer display capabilities because it proves that a real
target can consume the surface contract and a separate interaction provider
can connect to that target end to end.

- [x] Align Xallet and Jangolova on the provider-neutral
  `interaction.engine/v1alpha1` target-in lifecycle semantics.
- [x] Separate the target workload from the interaction-provider workload in
  OCI session composition.
- [x] Locally supply compatible target and interaction-provider OCI images;
  the Chromium target is registry-defined and the unpublished Jangolova image
  has an explicit local build.
- [x] Run live X11 and Wayland target-in smoke tests through Xallet's OCI
  controller, including a semantic call and authenticated X11 viewing.
- [~] Verify restart, failure, and cleanup behavior for the surface, target,
  provider, networks, secrets, and shared volumes. Verified: graceful provider
  disconnect ordering; configured OCI health failure observation; persisted
  daemon-restart reuse without duplicate instances; unhealthy interaction
  reconnection; partial-start network and application-volume rollback; and
  explicit retained-volume survival. Remaining: live forced-exit coverage for
  each role and orphan reconciliation beyond persisted instance IDs.

Acceptance: a target selected only through registry metadata starts on X11 and
Wayland and receives the surface attachment; a separately selected interaction
provider connects through a private target endpoint, reports health, and both
are fully removed by Xallet.

## D1: multi-monitor surfaces

- [x] Extend the surface request contract from one monitor to an ordered
  logical-output layout.
- [x] Validate unique monitor IDs, positive geometry and scale, non-ambiguous
  primary selection, and layout bounds.
- [x] Implement multiple X11 logical outputs.
- [x] Implement multiple Wayland outputs.
- [x] Support output position, scale, transform, and primary-display selection.
  Wayland implements all transforms; X11 rejects transforms that its RandR
  logical-monitor interface cannot apply.
- [x] Probe the compositor after startup and return the effective layout.
- [x] Report requested and effective layouts separately when the compositor
  adjusts a request.
- [x] Add unit, planner, container, restart, and layout-discovery tests.

Acceptance: a two-or-more-monitor request produces matching compositor outputs
and Xallet returns their observed geometry, scale, and primary selection.

## D2: GPU acceleration

- [x] Add `software`, `auto`, and `required` acceleration policies to the
  surface contract.
- [~] Discover host and OCI-engine GPU/device capabilities. Docker NVIDIA and
  generic GPU resources are detected conservatively; render-node discovery
  and non-Docker hardware inventories remain.
- [x] Add explicit render-device and GPU delegation to session workloads.
- [x] Support software fallback only for `auto`; never silently downgrade
  `required`.
- [x] Probe effective EGL, OpenGL, and Vulkan support inside the target runtime.
- [x] Return renderer, device, API, and driver observations as effective
  capabilities.
- [x] Fail planning before workload startup when required acceleration cannot
  be placed.
- [~] Add tests for software-only, successful GPU, automatic fallback, and
  required-GPU failure paths. Software rendering is live-tested on X11 and
  Wayland; hardware parsing/delegation and required-placement failure are unit
  tested. A real delegated-GPU smoke remains hardware-dependent.

Acceptance: Xallet can distinguish requested from effective acceleration and a
required GPU request never starts on an incompatible host or OCI engine.

## D3: audio runtime

- [x] Define surface audio input/output requests and effective capabilities.
- [x] Add an application-private PulseAudio runtime socket.
- [~] Attach authorized target and transport workloads to the audio runtime.
  Target attachment is implemented and live-tested; WebRTC and recording
  transport attachment belongs to D4 and D5.
- [x] Add input, output, mute, level, format, and device-selection controls.
- [x] Add separate grants for playback, microphone capture, and system-output
  capture.
- [x] Probe audio readiness and report effective devices and formats.
- [ ] Connect audio to WebRTC streaming and recording without exposing raw
  audio sockets.
- [x] Add cleanup, restart, authorization, and unavailable-device tests.

Acceptance: an authorized session can render and capture requested audio while
unauthorized workloads cannot reach the audio socket or media stream.

## D4: WebRTC viewing and normalized input

- [~] Define an authenticated WebRTC signaling and session contract. Shared
  viewer-session and transport contracts now cover native, VNC, WebRTC, RDP,
  and SPICE adapter registration.
- [ ] Add short-lived viewer credentials and explicit ICE/network policy.
- [ ] Stream low-latency surface video, with optional audio when D3 is
  available.
- [ ] Normalize keyboard, pointer, wheel, touch, focus, and gamepad events.
- [ ] Implement compositor/native input adapters behind the normalized input
  interface.
- [ ] Keep authenticated VNC-WebSocket as a compatibility transport.
- [~] Add independent view and control grants, revocation, rate limits, and
  audit events.
  View/input/capture grant checks and access audits are implemented; revocation
  is rechecked per operation. Basic per-surface capture/input rate limits are
  implemented; full WebRTC viewer lifecycle remains.
- [ ] Test reconnect, credential expiry, revocation, concurrent viewers, and
  input isolation.

Acceptance: an authorized client can view and control browser, Unity, Unreal,
or other interactive 2D/3D surfaces without receiving raw compositor access.

## D5: capture and artifacts

- [~] Define Xallet screenshot and recording request/response contracts.
  Native full-surface PNG capture and artifact retrieval/deletion are now
  available; selected-monitor capture and recording remain.
- [~] Implement full-surface and selected-monitor screenshots.
- [x] Implement managed native full-surface PNG screenshots.
- [~] Implement video recording and optional synchronized audio recording.
  Native MP4/WebM recording now has a start/stop lifecycle and finalizes into
  the managed artifact store; synchronized audio and OCI/VM recording remain.
- [~] Store outputs as durable Xallet artifacts rather than unmanaged paths.
  Native PNGs are stored in the managed artifact directory; persisted artifact
  metadata and retention policy remain.
- [ ] Record caller, grant, surface, monitor, time range, format, and content
  identity.
- [ ] Add capture lifecycle operations, retention policy, cancellation, and
  cleanup.
- [ ] Enforce separate screenshot, video, microphone, and system-audio grants.
- [ ] Test identity stability, authorization, failed captures, retention, and
  restart recovery.

Acceptance: captures are authorized, attributable, addressable artifacts with
durable metadata and no untracked output files.

## D6: native and VM surfaces

- [x] Define a common adapter interface for host-native and VM-owned surfaces.
- [x] Implement macOS host-native handles, permissions, capture, and input.
- [x] Implement Windows host-native handles, permissions, capture, and input.
- [x] Implement Linux host-native X11/Wayland discovery, capture, and input.
- [~] Add VM-provider adapters for complete guest desktop lifecycle. VM VNC
  and SPICE graphics now map into the shared transport contract; guest display
  lifecycle and reconnection remain provider-specific.
- [~] Normalize RDP, SPICE, VNC, WebRTC, and native transports behind typed
  surface endpoints.
  Typed transport endpoints and VM VNC/SPICE mapping are implemented; RDP and
  live WebRTC media adapters remain.
- [ ] Report guest OS, monitor topology, transport, acceleration, audio, and
  lifecycle capabilities.
- [ ] Test permission denial, host logout, guest restart, suspend/resume, and
  transport reconnection.

Acceptance: callers request capabilities and placement constraints without
embedding operating-system, hypervisor, or transport-specific lifecycle code.
The managed native surface API now provides the common capture/input boundary;
VM lifecycle and higher-level artifact retention remain separate roadmap work.
Full Windows and macOS guest desktops remain VM surfaces, not Linux OCI
surfaces.

## D7: runtime hardening

- [~] Add active surface, target, and provider health discovery with observed
  timestamps and failure reasons. OCI display-session GET observation is
  implemented; transport-specific active probes remain for later workstreams.
- [~] Add authorization checks for view, input, audio, capture, and recording.
  Audio is complete; native input and screenshot capture now require separate
  display grants. Recording and viewer-session grants remain.
- [ ] Emit audit records for session lifecycle, access, input grants, media,
  and artifacts.
- [ ] Add an architectural boundary test that prevents agent/model or
  interaction-engine implementation from entering Xallet's surface and target
  runtime.
- [~] Add daemon-restart recovery for surfaces, sessions, shared volumes,
  transports, and captures. Persisted OCI display applications now inspect and
  reuse healthy instances or reconcile desired state and provider connection;
  future transport and capture resources remain.
- [~] Add partial-start rollback and orphan-resource reconciliation tests.
  Application containers, networks, and application-lifecycle volumes are
  covered, including retained-volume behavior; label-based orphan discovery is
  not yet implemented.
- [ ] Add secret-rotation, credential-expiry, denial, and revocation tests.
- [ ] Add resource limits and abuse controls for viewers, input, recordings,
  frame rate, bandwidth, and storage.

Acceptance: Xallet recovers or cleans up deterministically after daemon,
container, target, provider, and transport failures, with every privileged operation
authorized and auditable.

## Recommended delivery order

| Order | Workstream | Depends on |
| --- | --- | --- |
| 1 | G0 target/provider integration gate | completed foundation |
| 2 | D1 multi-monitor | G0 |
| 3 | D2 GPU acceleration | G0 |
| 4 | D3 audio runtime | G0 |
| 5 | D4 WebRTC and input | D2; D3 for audio streaming |
| 6 | D5 capture and artifacts | D1; D3 for audio recording |
| 7 | D6 native and VM surfaces | normalized contracts from D1-D5 |
| Continuous | D7 runtime hardening | every delivered workstream |

Multi-monitor, GPU, and audio can proceed independently after G0. WebRTC
should reuse their effective capability and media contracts rather than
creating transport-specific alternatives.
