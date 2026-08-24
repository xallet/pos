# Jangolova Interaction Boundary

## Decision

Xallet owns display targets and their runtime. Jangolova owns interaction and
presentation engines that connect to those targets.

A target is the running browser, native application, Unity ppackage, Unreal
ppackage, or other scene process. Xallet places and supervises that process,
attaches it to a native, X11, Wayland, OCI, or VM display, and supplies typed
endpoints or handles to Jangolova. Jangolova does not create the target or own
its display lifecycle.

Neither product is the AI agent. External agents talk to Xallet protocols and
interfaces. Xallet applies identity, grants, approvals, routing, and audit;
Jangolova supplies replaceable interaction semantics for the selected target.

## Target-in runtime flow

```text
external agent / Xallet client
              |
       Xallet policy and API
              |
    +---------+------------------+
    |                            |
Xallet surface              Xallet target workload
(native/X11/Wayland/VM)      (browser/app/Unity/Unreal)
    |                            |
    +---- environment/handles ---+
                                 |
                    CDP/WebDriver/bridge endpoint
                                 |
                  Jangolova interaction provider
                                 |
                 semantic calls, health, and events
                                 |
                         Xallet controller/API
```

For example, Xallet starts Xvfb and a registered Chromium target workload,
injects `DISPLAY` into Chromium, and keeps Chromium's CDP endpoint private on
the application network. Xallet then asks Jangolova's Playwright adapter to
connect to `http://target:9222`. Jangolova returns an interaction instance and
capabilities, not a newly launched browser or a display endpoint.

## Ownership

| Xallet | Jangolova |
| --- | --- |
| Desired/observed display-session state | Interaction and presentation adapter discovery |
| Target executable image, command, environment, secrets, volumes, and lifecycle | Connect/disconnect adapter instances |
| Native, host, OCI, and VM placement | Playwright, Puppeteer, WebDriver, Safari MCP, and semantic bridge clients |
| X11, Wayland, VNC, WebRTC, audio, input, capture, and artifacts | Unity, Unreal, web, and native semantic integrations |
| Target endpoints and native/runtime handles | Adapter health, capabilities, calls, and events |
| Identity, grants, approvals, routing, and audit | Engine-specific interaction behavior |

Xallet must not import Jangolova packages or hardcode a Jangolova image in
runtime code. Both the interaction provider and target are selected from
registry manifests, where their deployable images or builds belong.
Jangolova must not own surfaces, VNC, OCI placement, target processes, or
Xallet authorization policy.

## Boundary protocol

The provider-neutral protocol version is `interaction.engine/v1alpha1`. The
Xallet schema is [`infra/protocol/display-engine/v1/provider.schema.json`](../../infra/protocol/display-engine/v1/provider.schema.json).
Jangolova implements this contract but does not own its namespace.

The operations are:

- discover available adapters;
- connect an adapter to a caller-owned target;
- read interaction-instance health;
- invoke a semantic method;
- read lifecycle and adapter events; and
- disconnect the interaction instance.

A connect request contains an `instanceId`, opaque engine selection, and a
target:

```json
{
  "apiVersion": "interaction.engine/v1alpha1",
  "instanceId": "session-browser-one",
  "engine": {
    "adapter": "playwright",
    "options": {}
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
  }
}
```

The response identifies the connected interaction instance and reports
health and semantic capabilities. Target endpoints remain Xallet-owned and
are not returned as provider-owned output.

## Registry contracts

An OCI interaction-provider workload advertises
`interaction.engine.provider.oci`; its HTTP endpoint advertises
`interaction.engine.provider`; and its bearer secret uses purpose
`interaction.engine.provider.bearer`.

An OCI target workload advertises `display.target.oci` and every surface it can
consume, such as `display.surface.consume.x11` or
`display.surface.consume.wayland`. Its runner declares the image or build,
command, environment, health check, volumes, devices, and private endpoints.
The session request maps typed target endpoint URLs to those declared runner
endpoints. Xallet rejects undeclared ports and non-`target` hostnames, and
forces target endpoints to application-only visibility.

## Migration from the launch model

| Removed launch-model concept | Target-in replacement |
| --- | --- |
| Provider receives `DISPLAY` or Wayland socket | Xallet injects them into the target workload |
| Provider launches the browser/application | Xallet starts a registered target workload |
| `engineEndpoints` in the session | `target.endpoints` plus target runner endpoints |
| `engineVolumes` in the session | `targetVolumes` |
| Provider returns engine endpoints | Session retains the caller-owned target endpoints |
| `launch`, `running`, `stop` | `connect`, `connected` health, `disconnect` |

Compatibility method names may remain briefly in client code, but new session
requests using `engineEndpoints` or `engineVolumes` are rejected. New code must
implement only the target-in model.

## Alignment status

- [x] Xallet client and schema use the provider-neutral
  `interaction.engine/v1alpha1` contract.
- [x] OCI sessions compose surface, target, interaction provider, and optional
  authenticated X11 viewer gateway as separate services.
- [x] Surface environment and Wayland socket volumes attach to the target only.
- [x] Provider and target images, commands, health checks, endpoints, and
  credentials come from registry workloads.
- [x] Target endpoint validation keeps target control private to the
  application network.
- [x] Interaction health, calls, events, and disconnect are represented in the
  Xallet client.
- [x] Locally supply compatible provider and Chromium target OCI workloads.
- [x] Run live X11 and Wayland target-in smoke tests with semantic browser
  interaction and authenticated X11 viewing.
- [ ] Verify restart, partial-start rollback, and cleanup across both
  workloads and the surface.
