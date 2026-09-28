# Xallet Interfaces

Interface projects translate external clients and protocols into Xallet
contract calls. HTTP, ACP, CLI, and future client-facing surfaces belong here.

An Interface may depend on `github.com/xallet/xallet/protocol` and approved client SDKs. It must
not call a component's private implementation directly or access kernel state
outside the kernel contract.

- `http/` defines the HTTP Interface Package contract and route contribution
  boundary. The runtime supplies an authentication-aware facade; it does not
  expose its database or provider implementations to the interface. Xallet
  ships one built-in public HTTP Interface: `xallet-api-v1` at `/v1`. The
  retired `/api` compatibility interface is not registered, selectable, or
  distributed. Kernel peer transports use their own authenticated protocol
  boundaries and are not public HTTP resources; the HTTP-carried peer gateway
  and signed peer enrollment use `/rpc/xallet.peer.v1/...`, Link command
  delivery uses `/rpc/xallet.link.v1/...`, and snapshot handoff callbacks use
  `/rpc/xallet.storage.v1/...`.
  The public V1 response projections and the V1 OpenAPI document are owned by
  this package as wire-level contracts. Runtime code adapts kernel and host
  records into these models; clients do not receive runtime or kernel types.
  The V1 interface also owns the `/v1/composition`, `/v1/activity`,
  `/v1/capabilities`, `/v1/capabilities/explain`, `/v1/operations/{id}`, and
  the `/v1` metadata and `/v1/openapi.json` entry routes, `/v1/connections`
  and `/v1/permissions` CRUD routes, `/v1/pockets` and `/v1/loads` resource
  and action routes, and asks the host facade only for public projections and
  action results, including Worker Handoff records and actions plus Computer
  monitoring and refresh, plus Entity/Profile setup, recovery, security, and
  passkey routes. The runtime facade retains a temporary fallback handler for
  optional hosts, but the active V1 route families are owned by public source
  contracts in this package.
  Process-backed HTTP Interfaces use the versioned
  `xallet.interface.v1` request/response contract. The host strips transport
  credentials and forwards only bounded HTTP metadata over Package IPC; an
  external Interface Package does not receive a database, provider object, or
  live host request. Registry-selected process Interfaces can replace a
  built-in route prefix while retaining the kernel's auth, CORS, approval,
  audit, and lifecycle boundary. Product routes that need state call named
  facade methods over a separate private host IPC endpoint; the shipped
  `xallet-api-v1` Package is the reference implementation.
- `acp/` contains the ACP bridge, router, and event sink Interface Package.
- `vncgateway/` contains the authenticated WebSocket byte gateway for private
  VNC, RDP, and SPICE display streams. It owns transport framing only; viewer
  clients retain protocol-aware rendering.
