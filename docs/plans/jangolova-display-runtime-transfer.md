# Jangolova Display Runtime Transfer

## Decision

Jangolova is the display-engine layer. Xallet is the display-runtime layer.

Jangolova launches or attaches to engines such as Chromium, WebKit, Gecko,
SpiderMonkey, Unity, and Unreal Engine. Xallet decides where their output is
presented and exposes that display to users and external agents through
protocols and interfaces such as CDP, VNC, WebRTC, input, observation, and
capture.

Neither product contains an AI agent. External agents communicate with Xallet.
The current experimental Grimlock code is therefore outside this transfer and
must eventually move to an agent product or be removed from Jangolova; it must
not be moved into Xallet.

## Runtime flow

```text
external agent / Xallet client
              |
      Xallet protocols and grants
              |
      Xallet display runtime
       |                 |
 creates surface      selects engine
 (window/Xvfb/etc.)      |
       |                 v
       |        Jangolova engine provider
       |                 |
       +--- environment/handle
                         |
                  launched engine
                         |
          CDP / BiDi / bridge endpoint
                         |
                 Xallet controller
                         |
          VNC / WebRTC / capture / input
```

For example, Xallet opens an Xvfb surface and supplies `DISPLAY` to Jangolova.
Jangolova launches Chromium with that environment and returns its CDP endpoint.
Xallet attaches the CDP controller and may expose the Xvfb surface through VNC.

## Ownership

### Jangolova

- engine discovery, installation metadata, launch, attach, health, and stop;
- Chromium, WebKit, Gecko, and SpiderMonkey engine adapters;
- Unity and Unreal engine adapters and engine-side integration packages;
- generic native executable and web-project engine lifecycle;
- engine-native endpoint discovery;
- a small, versioned engine-provider protocol implemented for Xallet.

### Xallet

- display-session desired and observed state;
- physical, virtual, container, and remote placement;
- local windows, X11, Wayland, Xvfb, framebuffers, and browser canvases;
- CDP, WebDriver BiDi, Playwright, Puppeteer, pointer, and keyboard control;
- VNC, WebRTC, screenshots, recording, and artifact access;
- semantic observations, actions, events, idempotency, grants, approvals, and
  audit;
- the protocols and APIs presented to external agents.

## Current file map

The existing Jangolova repository mixes the two responsibilities.

| Current Jangolova code | Destination |
| --- | --- |
| `adapters/chromium` | Remain in Jangolova |
| `adapters/webproject` | Remain in Jangolova |
| `adapters/nativeprocess` | Remain in Jangolova |
| `integrations/unity` | Remain in Jangolova |
| `adapters/cdp` | Moved to `xallet/backend/internal/display/cdp` |
| `internal/cdp` | Moved to `xallet/backend/internal/display/cdp` |
| `adapters/webscene` controller side | Moved to `xallet/backend/internal/display/webscene` |
| `adapters/nativebridge` controller side | Move to Xallet |
| `internal/orchestrator/interaction.go` | Move to Xallet display contracts |
| surface contracts | Moved to `xallet/backend/internal/display/surface.go` |
| surface lifecycle | Moved to Xallet managed host/OCI workloads |
| connector contracts | Move to Xallet |
| `cmd/xpost` | Moved to `xallet/backend/cmd/xpost` |
| remaining `cmd/xpost*` | Move to Xallet development/display tooling |
| Xvfb/VNC/container display environment | Moved to `xallet/infra/display/x11` |
| Unity engine-side bridge code | Remain in Jangolova |
| experimental Grimlock agent code | Move outside both products or remove |

The current session manifest and orchestrator also mix engine and display
lifecycle. They will be split rather than copied whole.

## Boundary contract

Xallet should not import Jangolova Go packages. Jangolova exposes an
engine-provider protocol with operations equivalent to:

- `engines.discover`
- `engine.launch`
- `engine.attach`
- `engine.health`
- `engine.stop`

An engine launch request includes the engine kind, source, arguments,
placement-scoped environment, and opaque engine options. Its result includes an
engine instance ID and typed endpoints, for example CDP, WebDriver BiDi, a
native semantic bridge, logs, or health.

Secrets and session authorization stay in Xallet. Jangolova receives only the
session-scoped values required to launch the engine.

## Migration order

1. [x] Define the first Xallet client/schema and Jangolova engine-provider
   protocol with discovery, launch, health, stop, and container-resolvable
   endpoint metadata.
2. [x] Move the generic CDP transport and controller into Xallet and attach it
   to typed endpoints returned by Jangolova.
3. Move semantic controller clients into Xallet while retaining engine-side
   Unity/web implementations in Jangolova.
   - [x] `webscene`
   - [ ] `nativebridge`
4. Implement Xallet surface and connector adapters; move Xvfb/VNC assets.
   - [x] native-host, host-X11, and OCI-X11 surface lifecycle
   - [x] X11/VNC OCI display environment
   - [x] authenticated, loopback-bound VNC-WebSocket gateway
   - [x] private multi-service OCI surface/provider/browser session
   - [x] isolated surface network plus provider/gateway ingress network for
     loopback publication and engine egress
   - [x] caller-declared engine endpoint publications and volumes; no
     Chromium/CDP defaults in Xallet's generic session runtime
   - [x] provider-neutral session composition from a registered workload;
     provider image, command, health, endpoints, and bearer credential mapping
     are no longer embedded in Xallet runtime code
5. Split the session manifest: Xallet owns the display session, Jangolova
   receives only an engine launch specification.
6. Replace Jangolova's combined runner with the engine-provider service.
7. Remove migrated controllers, connectors, surfaces, policy, and display
   orchestration from Jangolova after cross-repository conformance tests pass.

During migration, existing Jangolova tests remain operational until their
Xallet replacements pass. Code is removed from Jangolova only after the
corresponding Xallet package is verified.
