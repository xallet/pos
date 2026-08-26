# ACP Interop Plugin

ACP is an external agent-interoperability protocol. Xallet provides it as the
registry-distributed `xallet.io/acp` plugin rather than embedding ACP transport
behavior in `xalletd`.

## Boundary

`xalletd` owns entity identity, Pocket intent, session identity, grants,
approvals, routing, and audit. The ACP plugin owns only transport mechanics:

- ACP stdio JSON-RPC framing and compatibility;
- the bridge that translates an ACP client connection to normalized Xallet
  activity requests; and
- the HTTP router that manages configured local ACP agent processes.

The plugin does not become an ACP-specific control plane. In particular, an
ACP bridge's local session/task records are temporary protocol state; durable
session and task ownership remains with Xallet.

## One plugin, three modes

The single `xallet-package-acp` artifact has three modes:

```text
xallet-package-acp             xallet.plugin.v1 handshake/lifecycle process
xallet-package-acp bridge      long-lived ACP stdio bridge
xallet-package-acp router      authenticated HTTP router for local ACP agents
```

The plugin manifest is
[`infra/registry/plugins/acp.xallet.yaml`](../infra/registry/plugins/acp.xallet.yaml).
It advertises `kind=interface`. `interface` is a protocol boundary kind, not a
fifth Package role. ACP's Package role is `worker` because it performs active
agent-session work; it does not own a Pocket Item's browser, container,
virtualizer, display, storage, or network.

Its declared plugin surfaces are `interface`, `event-source`,
`event-consumer`, and `transport`. These describe the boundaries it exposes;
they do not grant ACP ownership of Xallet's durable sessions, approvals, or
audit records.

## Router configuration

The router accepts the existing agent configuration format. Start it with:

```sh
xallet-package-acp router --config router.config.json
```

`XALLET_ACP_ROUTER_CONFIG` supplies the default config path. The router's
authentication token remains local configuration; it is never placed on the
Xallet plugin protocol wire.

## Bridge configuration

Start a stdio bridge with:

```sh
xallet-package-acp bridge
```

The existing `XALLET_ACP_EVENT_SINK_*`, source-node, workspace, purpose, and
title environment settings remain plugin-local secret/configuration bindings.
The bridge emits normalized `xallet.acp.activity.v1` activity payloads to the
configured sink.
