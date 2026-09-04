# Display Surfaces

Xallet owns display placement, targets, and lifecycle. Jangolova connects an
interaction or presentation engine to a caller-owned target through typed
endpoints or handles. The complete boundary is documented in
[`plans/jangolova-display-runtime-transfer.md`](plans/jangolova-display-runtime-transfer.md).

The surface request contract is
[`protocol/display-surface/v1/surface.schema.json`](../protocol/display-surface/v1/surface.schema.json).
The OCI session contract is
[`protocol/display-session/v1/oci-session.schema.json`](../protocol/display-session/v1/oci-session.schema.json).

## Placements

- `host-native` attaches to the current operating-system display through the
  platform-native adapter. It starts no helper process. The adapter exposes
  typed `native.capture` and `native.input` handles and enforces the desktop
  session boundary before invoking macOS, Windows, or Linux host APIs.
- `host-x11` starts Xvfb as a Xallet-managed host process and returns its
  `DISPLAY` environment.
- `oci-x11` runs Xvfb through Xallet's managed OCI path and supplies private
  X11 and raw VNC endpoints to workloads in the application.
- `oci-wayland` runs a headless wlroots/Sway compositor, exposes no host display port, and shares
  its socket with a target through an application-lifecycle named volume.
- `virtualizer` attaches an authenticated Xallet viewer gateway to an existing,
  running virtualizer Load. The VM stays a Virtualizer Load; the gateway is a
  separate Container Load and is removed when the surface closes.

Every surface reports its requested layout as `requestedMonitors` and its
actively observed compositor layout as `monitors`, alongside `backend` and
`capabilities`. OCI Wayland also returns scoped handles such as:

```json
{
  "wayland.runtime.volume": "display-surface-scene-wayland-runtime",
  "wayland.runtime.directory": "/run/xallet-wayland",
  "wayland.socket": "wayland-0"
}
```

X11 and Wayland surfaces accept ordered layouts of up to 32 logical monitors.
Each monitor has a stable ID, logical position and dimensions, scale,
transform, and one unambiguous primary selection. Layouts must begin at `0,0`,
must not overlap, and their bounds must match the surface dimensions. Xallet
configures RandR logical monitors for X11 and headless wlroots outputs for
Wayland, then probes the running surface before returning it. X11 supports
position, scale metadata, and primary selection; transforms are rejected
because Xvfb's RandR logical-monitor interface cannot apply them. Wayland
supports the full transform set in the schema.

Acceleration requests use an explicit policy:

- `software` (the default) uses the available software renderer;
- `auto` delegates a GPU only when the selected OCI-engine inventory actively
  advertises `device.gpu`, otherwise it falls back to software;
- `required` adds `device.gpu` to placement requirements and fails planning
  before networks, volumes, or containers are created when it is unavailable.

The target receives the explicit GPU assignment when selected. After startup,
Xallet runs EGL, OpenGL, and Vulkan probes inside the target and returns the
effective mode, renderer/device/driver details, supported APIs, observation
time, and fallback reason. A required request is rolled back if the active
probe does not observe a hardware renderer. Requested policy and effective
renderer state are therefore never treated as the same fact.

## Private audio runtime

OCI sessions can request playback, microphone capture, and system-output
capture independently through `surface.audio`. Each operation requires its own
enabled, automatic control-plane grant with the matching event type:

- `display.audio.playback`
- `display.audio.microphone`
- `display.audio.system-capture`

When authorized, Xallet starts an application-private PulseAudio service with
a null output, its monitor source, and a microphone source. Its Unix socket is
stored in an application-lifecycle volume mounted only into the audio service
and target. The interaction provider receives neither the volume nor
`PULSE_SERVER`. Standalone surfaces reject audio because the security boundary
requires display-session composition.

The request supports sample format, rate, channel count, selected devices,
independent input/output mute, and levels from 0 through 100. Xallet actively
discovers the effective devices and format after startup and returns them in
`surface.audio`; it does not return the raw socket path. Authorization and stop
events are written to the control-plane audit log.

```json
{
  "surface": {
    "placement": "oci-wayland",
    "audio": {
      "playback": true,
      "microphone": true,
      "systemCapture": true,
      "outputLevel": 75,
      "inputLevel": 60,
      "inputMuted": true,
      "format": {
        "sampleFormat": "s16le",
        "sampleRate": 48000,
        "channels": 2
      },
      "grants": {
        "playback": "grant-playback",
        "microphone": "grant-microphone",
        "systemCapture": "grant-system-audio"
      }
    }
  }
}
```

WebRTC and recording workloads will receive the same volume only after their
own grants are validated in D4 and D5; those transports never expose the raw
audio socket to viewers.

## Standalone surfaces

Create a native attachment:

```http
POST /api/display/surfaces
Content-Type: application/json

{
  "id": "main-window",
  "placement": "host-native",
  "access": {
    "view": "grant-display-view",
    "input": "grant-display-input",
    "capture": "grant-display-capture"
  }
}
```

Native surfaces can be viewed and controlled through the managed surface
transport:

```http
GET /api/display/surfaces/main-window/capture
Content-Type: image/png

GET /api/display/surfaces/main-window/capture?artifact=true
Content-Type: application/json

POST /api/display/surfaces/main-window/input
Content-Type: application/json

{"kind":"key","key":"ENTER"}
```

The artifact form returns a managed artifact record, which can be retrieved or
deleted through `/api/display/artifacts/{artifactId}`. Artifact reads require
the surface view grant.

Viewer sessions use one transport contract across native and compositor-backed
surfaces:

```http
POST /api/display/viewers
Content-Type: application/json

{"id":"viewer-one","surfaceId":"main-window","transport":"native","viewGrant":"grant-display-view","captureGrant":"grant-display-capture"}
```

The same endpoint accepts `vnc`, `webrtc`, `rdp`, and `spice` transport names.
The authenticated gateway passes VNC, RDP, and SPICE bytes over WebSocket; the
chosen viewer client remains responsible for protocol-aware rendering. WebRTC
media negotiation remains provider-owned. Native capture is limited to 60
requests per minute per surface and native input to 120 requests per minute per
surface.

VM graphics use the same transport vocabulary: QEMU `vnc` graphics map to a
private VNC endpoint, while `virtio`/SPICE graphics map to a private SPICE
endpoint. The VM supervisor still owns guest lifecycle and health.

Attach a viewer surface to a live VM Load:

```http
POST /api/display/surfaces
Content-Type: application/json

{
  "id": "ubuntu-desktop",
  "placement": "virtualizer",
  "virtualizerLoad": "load-ubuntu-desktop",
  "gatewayPort": 16080,
  "gatewayTokenEnvironment": "XALLET_VNC_GATEWAY_TOKEN",
  "access": { "view": "grant-display-view" }
}
```

Xallet resolves the VM's private VNC/RDP/SPICE endpoint, starts the registry
service `xallet.display-vnc-gateway.oci` with a `host-gateway` mapping, and
returns `ws://127.0.0.1:16080/v1/{vnc|rdp|spice}`. The gateway token remains a
required secret; the VM transport itself never becomes a published host or
entity endpoint. Deleting `ubuntu-desktop` stops only its gateway Load.

Capture and input are only available while the native surface is attached and
remain behind the display control-plane authorization boundary. macOS uses
Screen Recording/Accessibility permissions, Windows uses the interactive
desktop session, and Linux uses the active compositor/input session.
When the runtime has a control plane, `access.view`, `access.input`, and
`access.capture` must reference enabled automatic grants carrying
`display.view`, `display.input`, and `display.capture` respectively.

Create a host-managed X11 display:

```json
{
  "id": "browser-display",
  "placement": "host-x11",
  "displayNumber": 99,
  "width": 1920,
  "height": 1080,
  "depth": 24
}
```

Create a two-monitor Wayland layout (omitted `width` and `height` are derived
from the layout bounds):

```json
{
  "id": "dual-display",
  "placement": "oci-wayland",
  "monitors": [
    {
      "id": "left",
      "x": 0,
      "y": 0,
      "width": 1280,
      "height": 720,
      "scale": 1,
      "transform": "normal",
      "primary": true
    },
    {
      "id": "portrait",
      "x": 1280,
      "y": 0,
      "width": 720,
      "height": 1280,
      "scale": 1,
      "transform": "90"
    }
  ]
}
```

Create OCI X11 or Wayland surfaces by selecting `oci-x11` or `oci-wayland`.
A standalone Wayland consumer must mount the returned runtime volume at the
returned runtime directory. OCI display sessions perform that attachment for
their registered target workload.

Delete a surface and stop its managed workload:

```http
DELETE /api/display/surfaces/{surfaceId}
```

Standalone OCI X11 endpoints are loopback-bound. Multi-service sessions keep
raw X11 and VNC application-private and publish only the authenticated viewer
gateway.

## OCI display sessions

`POST /api/display/sessions` creates one managed display Pocket. An X11
session contains four independently registered Container Items:

1. a registry-selected X11 surface (`xallet.display-surface.x11.oci` by default);
2. a registry-selected target workload, such as Chromium or Unity;
3. a registry-selected Jangolova interaction-provider workload; and
4. a registry-selected authenticated VNC-WebSocket gateway
   (`xallet.display-vnc-gateway.oci` by default).

A Wayland session contains the surface, target, and interaction provider. It
does not include the VNC gateway.

The default Wayland surface is `xallet.display-surface.wayland.oci`; private
audio, when requested, resolves `xallet.display-audio.oci`. The request may
pin any of these selections with `surfaceLoad`, `audioLoad`, or `gatewayLoad`.

### Native displays, virtualizers, and organizers

An interactive host display is observed as the `package:organizer/display-native`
Organizer Package when the node inventory reports `runtime.display.native`. It
is not a service Item or Load: the native Organizer capability is used when a
caller opens a `host-native` surface.

A complete guest desktop is a Virtualizer Item. The registry starter
`xallet.display-virtualizer.qemu` declares a QEMU guest with a private VNC
transport:

```yaml
apiVersion: xallet.io/v1alpha1
kind: Pocket
metadata:
  name: isolated-desktop
spec:
  items:
    - id: desktop
      kind: virtualizer
      source: xallet.display-virtualizer.qemu
      desiredStatus: running
```

Terraform or Kubernetes becomes an Organizer only when it reconciles an
external display environment. The runtime Items it owns reference that
Organizer; the Organizer itself never materializes a Load:

```yaml
apiVersion: xallet.io/v1alpha1
kind: Pocket
metadata:
  name: cloud-desktop
spec:
  items:
    - id: terraform-display
      kind: organizer
      plugin:
        source: xallet.io/terraform
        version: ^0.1.0
      provider: terraform
      project: display-environment
      cwd: infra/display-environment
      approval: required
      desiredStatus: running
    - id: remote-desktop
      kind: virtualizer
      source: xallet.display-virtualizer.qemu
      organizer: terraform-display
      desiredStatus: running
```

The target receives `DISPLAY` for X11 or the Wayland environment and socket
volume for Wayland. The interaction provider receives only the typed target
endpoints or handles in the connect request. It never receives the surface
environment and does not launch the target.

All Container Items are pinned to one OCI engine because private networks and named
socket volumes are local to that engine. Set `containerEngine`, or select
provider and target workloads with compatible engine pins.

Set independent provider and viewer secrets before starting `xalletd`:

```sh
export XALLET_DISPLAY_PROVIDER_TOKEN="provider-session-secret"
export XALLET_VNC_GATEWAY_TOKEN="viewer-session-secret"
```

### Browser example

The repository includes the test/reference workload
`xallet.chromium-target.oci`. That workload—not Xallet core and not
Jangolova—declares the Chromium image/build, command, private CDP port, health
check, and surface capabilities.

```http
POST /api/display/sessions
Content-Type: application/json

{
  "id": "browser-one",
  "providerWorkload": "jangolova.engine-provider.oci",
  "targetWorkload": "xallet.chromium-target.oci",
  "engine": {
    "adapter": "playwright"
  },
  "target": {
    "kind": "browser",
    "endpoints": [
      {
        "name": "cdp",
        "protocol": "cdp",
        "url": "http://target:9222"
      }
    ]
  },
  "targetVolumes": [
    {
      "source": "display-session-browser-one-profile",
      "target": "/data/browser-profile",
      "type": "named",
      "lifecycle": "retain"
    }
  ],
  "providerPort": 7391,
  "gatewayPort": 6080,
  "containerEngine": "docker"
}
```

Xallet materializes the surface and target as Loads, waits for the target and
provider to be healthy, and then sends an `interaction.engine/v1alpha1`
connect request. The response identifies the owning Pocket as `pocketId`
and never emits the retired `applicationId` product field. The session
response contains the Xallet-owned target plus the connected
Jangolova interaction instance and its semantic capabilities.

`GET /api/display/sessions/{sessionId}` actively inspects the managed OCI
instances and the provider interaction instance. The response includes
timestamped `surface`, `target`, and `provider` observations with status,
health, and a failure reason when one is available.

Target endpoint names and ports must match endpoints declared by the selected
target workload. Endpoint URLs must use the private `target` service alias;
Xallet forces target endpoints to application-only visibility and never
publishes them on the host. Browser, CDP, profile, sandbox, Unity, or Unreal
defaults do not exist in Xallet session code.

The Chromium workload is intentionally a local test/reference image. Xallet's
managed Pocket planner builds `xallet/chromium-target:local` from
`infra/image/chromium`. Build the unpublished Jangolova provider
image from its repository before running the live integration test:

```sh
docker build \
  -f deploy/engine-runtime/Containerfile \
  -t jangolova/engine-runtime:latest \
  /path/to/jangolova

cd /path/to/xallet/backend
XALLET_OCI_DISPLAY_SMOKE=1 \
  go test ./internal/runtime -run TestOCIDisplaySessionSmoke -v -count=1
```

The smoke runs both X11 and Wayland. It verifies provider connection, a
semantic browser `describe` call, X11 viewer authentication, and complete
Pocket cleanup. Set `XALLET_OCI_DISPLAY_TARGET_WORKLOAD` only to test a
different registered target.

### Wayland example

```json
{
  "id": "scene-one",
  "surface": {
    "placement": "oci-wayland",
    "width": 1920,
    "height": 1080
  },
  "providerWorkload": "jangolova.engine-provider.oci",
  "targetWorkload": "example.unity-target.oci",
  "engine": {
    "adapter": "unity-bridge"
  },
  "target": {
    "kind": "unity",
    "endpoints": [
      {
        "name": "bridge",
        "protocol": "websocket",
        "url": "ws://target:7070"
      }
    ]
  },
  "providerPort": 7391,
  "containerEngine": "docker"
}
```

Do not supply `gatewayPort` or `gatewayTokenEnvironment` for Wayland. An
authenticated Wayland-capable viewer will be added through the WebRTC
transport workstream.

## Registry selection

The session contains no hardcoded provider or target image. It resolves:

- an interaction provider by service ID or
  `interaction.engine.provider.oci`; and
- a target by service ID or `display.target.oci`.

Ambiguous capability matches require an explicit workload ID. The target must
advertise `display.surface.consume.x11` or
`display.surface.consume.wayland` for the requested backend. There is no
implicit legacy X11 compatibility.

The provider manifest owns its HTTP endpoint and bearer-secret mapping. The
target manifest owns executable runtime details and its private control
endpoints. This keeps Chromium, Unity, Unreal, and other target assumptions in
workload data rather than Xallet core.

## Viewer access and cleanup

For X11, connect to `ws://127.0.0.1:6080/v1/vnc` with:

```http
Authorization: Bearer viewer-session-secret
```

The WebSocket carries binary RFB/VNC messages. Raw passwordless VNC never
leaves the internal application network.

Stop the complete session:

```http
DELETE /api/display/sessions/browser-one
```

Xallet first requests provider-neutral interaction disconnect, then application
dependency order stops the provider container before the target and the target
before the surface. Application-lifecycle networks and volumes are removed;
target volumes survive only when their lifecycle is explicitly `retain`.

Persisted display-session metadata contains provider endpoint and token
environment names, never token values. On daemon restart Xallet inspects the
persisted OCI instance IDs, reuses healthy instances, reconciles desired
stopped/running state, and reconnects a missing or unhealthy interaction
instance without duplicating healthy target or surface containers.
