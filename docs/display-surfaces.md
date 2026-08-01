# Display Surfaces

Xallet owns display placement and lifecycle. Jangolova receives only the
surface environment or native handle required to launch a selected display
engine.

The request contract is published at
`protocol/display-surface/v1/surface.schema.json`.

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

`POST /api/display/sessions` creates one managed application containing:

1. an X11 surface service;
2. a Jangolova engine-provider service that launches the selected browser or
   native engine; and
3. Xallet's authenticated VNC-WebSocket gateway.

All three services share an internal application network. Raw X11 and VNC are
application-only endpoints. Provider, CDP, and gateway ports are published on
host loopback only.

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
  "engine": {
    "adapter": "chromium",
    "source": "https://example.com"
  },
  "providerPort": 7391,
  "cdpPort": 9222,
  "gatewayPort": 6080,
  "containerEngine": "docker"
}
```

Xallet waits for the surface and provider, launches the engine through the
authenticated provider API, and returns the resolved loopback CDP and
VNC-WebSocket endpoints. Chromium profiles are retained in a Xallet-managed
volume.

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
