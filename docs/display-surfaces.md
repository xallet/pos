# Display Surfaces

Xallet owns display placement and lifecycle. Jangolova receives only the
surface environment or native handle required to launch a selected display
engine.

The request contract is published at
`protocol/display-surface/v1/surface.schema.json`.

The target runtime layers, security model, operating-system boundary, and
delivery phases are documented in
[`plans/display-runtime-expansion.md`](plans/display-runtime-expansion.md).

## Placements

- `host-native` uses the current operating-system display. It starts no helper
  process and passes no `DISPLAY` override, so Chromium, Unity, Unreal, or a
  native process can open on the physical machine.
- `host-x11` starts Xvfb as a Xallet-managed host process. Xallet persists and
  reconciles that workload and passes `DISPLAY=:N` to Jangolova.
- `oci-x11` builds and runs `infra/display/x11` through Xallet's existing
  managed OCI path. Docker, Podman, or Apple Container placement is selected by
  the normal application planner. The workload provides private X11 and VNC
  endpoints and Xallet passes its resolved `DISPLAY` value to Jangolova.
- `oci-wayland` builds and runs headless Weston from `infra/display/wayland`.
  It exposes no host port. Xallet returns `WAYLAND_DISPLAY`,
  `XDG_RUNTIME_DIR`, and a named-volume handle so an authorized engine
  workload can mount the private Wayland socket.

Every returned surface declares its effective `backend`, `monitors`, and
`capabilities`. OCI Wayland additionally returns these handles:

```json
{
  "wayland.runtime.volume": "display-surface-scene-wayland-runtime",
  "wayland.runtime.directory": "/run/xallet-wayland",
  "wayland.socket": "wayland-0"
}
```

The current X11 and Wayland implementations provide one software-rendered
monitor. A multi-monitor request is rejected until the compositor adapters can
create and actively report each requested output.

The surface container does not contain an AI agent and does not own browser
behavior. It is only a display environment. Browser/native engine lifecycle
remains in Jangolova; CDP, VNC publication, observation, input, grants, and
audit remain in Xallet.

## API

Create a native host surface:

```http
POST /api/display/surfaces
Content-Type: application/json

{
  "id": "main-window",
  "placement": "host-native"
}
```

Create a local virtual display:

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

Create an OCI-backed virtual display for an engine running on the host:

```json
{
  "id": "isolated-browser-display",
  "placement": "oci-x11",
  "displayNumber": 99,
  "connectHost": "127.0.0.1"
}
```

Create an OCI-backed headless Wayland display for an engine running in a peer
container:

```json
{
  "id": "scene",
  "placement": "oci-wayland",
  "width": 1920,
  "height": 1080,
  "waylandDisplay": "wayland-0",
  "runtimeDirectory": "/run/xallet-wayland"
}
```

Wayland cannot be consumed through `connectHost`. The engine workload must
mount the returned `wayland.runtime.volume` at the returned runtime directory.
OCI display-session composition performs that attachment automatically for the
registered engine-provider workload.

For an engine in another Docker/Podman container, use the runtime's host alias,
for example `host.docker.internal`, as `connectHost`. A later display-session
application will place the surface and engine in one application network and
use a private service alias instead.

Delete a surface and stop its managed workload:

```http
DELETE /api/display/surfaces/{surfaceId}
```

For standalone OCI surfaces, private X11 and passwordless VNC endpoints are
loopback-bound. Multi-service sessions keep raw VNC internal and publish only
the authenticated gateway described below.

## Private OCI display sessions

`POST /api/display/sessions` creates one managed application. Omitting
`surface.placement` preserves the original `oci-x11` behavior and includes:

1. an X11 surface service;
2. a registered engine-provider workload that launches the selected browser
   or native engine; and
3. Xallet's authenticated VNC-WebSocket gateway.

All three services share an internal `display` application network. The
surface joins only that network, so raw X11 and VNC remain application-only.
The provider and authenticated gateway additionally join an `ingress` network
for outbound engine traffic and loopback host publication. The provider,
gateway, and any caller-declared engine endpoints remain bound to host loopback.

Selecting `oci-wayland` instead creates two services: the headless Weston
surface and the registered engine provider. Both mount the same
application-lifecycle Wayland runtime volume. Xallet injects
`WAYLAND_DISPLAY` and `XDG_RUNTIME_DIR` into the provider and publishes no raw
Wayland or VNC endpoint.

All services in a display session are pinned to one OCI engine because private
application networks and named socket volumes are local to that engine. Set
`containerEngine` explicitly, or select a provider workload whose OCI runner
pins an engine.

Set independent provider and gateway secrets before starting `xalletd`:

```sh
export XALLET_DISPLAY_PROVIDER_TOKEN="provider-session-secret"
export XALLET_VNC_GATEWAY_TOKEN="viewer-session-secret"
```

Create a Chromium session:

```http
POST /api/display/sessions
Content-Type: application/json

{
  "id": "browser-one",
  "providerWorkload": "jangolova.engine-provider.oci",
  "engine": {
    "adapter": "chromium",
    "source": "https://example.com",
    "options": {
      "address": "http://0.0.0.0:9222",
      "profileDir": "/data/browser-profile",
      "noSandbox": true,
      "allowRemoteDebugging": true
    }
  },
  "engineEndpoints": {
    "automation": {
      "target": 9222,
      "published": 9222,
      "protocol": "http",
      "visibility": "private"
    }
  },
  "engineVolumes": [{
    "source": "display-session-browser-one-profile",
    "target": "/data/browser-profile",
    "type": "named",
    "lifecycle": "retain"
  }],
  "providerPort": 7391,
  "gatewayPort": 6080,
  "containerEngine": "docker"
}
```

Xallet waits for the surface and provider, launches the engine through the
authenticated provider API, and returns its typed endpoints with declared
container ports resolved to host loopback. Engine options and volumes are
explicit request data: Xallet does not inject Chromium, CDP, profile, sandbox,
or adapter-specific defaults. For X11, the VNC-WebSocket endpoint is owned by
Xallet's surface runtime and returned separately.

Create a headless Wayland session:

```json
{
  "id": "scene-one",
  "surface": {
    "placement": "oci-wayland",
    "width": 1920,
    "height": 1080
  },
  "providerWorkload": "jangolova.engine-provider.oci",
  "engine": {
    "adapter": "scene-engine",
    "source": "/workspace/scene"
  },
  "providerPort": 7391,
  "containerEngine": "docker"
}
```

Do not provide `gatewayPort` or `gatewayTokenEnvironment` for Wayland. A
Wayland session returns its private socket-volume handles and effective
capabilities, but no viewer endpoint. An authenticated Wayland-capable viewer
will be supplied by the later WebRTC transport layer.

The session contains no provider image, command, health-check, or credential
mapping. `providerWorkload` selects a registry service that owns those details.
When it is omitted, Xallet resolves exactly one workload advertising
`display.engine.provider.oci`; ambiguous capability matches must be resolved by
supplying the service ID explicitly. Provider endpoint and bearer-secret
purposes are declared by the workload, so Xallet core does not know which
provider implementation is selected.

Provider workloads may declare supported surface backends with
`display.surface.consume.x11` and `display.surface.consume.wayland`. Wayland
sessions require the explicit Wayland capability. Providers without any
surface-consumption declaration retain legacy X11 compatibility only.

Connect to `ws://127.0.0.1:6080/v1/vnc` with:

```http
Authorization: Bearer viewer-session-secret
```

The WebSocket carries binary RFB/VNC messages. Raw passwordless VNC never
leaves the internal application network.

Stop the application and engine container:

```http
DELETE /api/display/sessions/browser-one
```

The request schema is
`protocol/display-session/v1/oci-session.schema.json`.
