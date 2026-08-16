# Xallet low-level runtime ABI

This directory defines the language-neutral runtime contract shared by Go,
Rust, Swift, and Kotlin hosts. It is intentionally a small C ABI, not a
second copy of the runtime control plane or a mandatory native implementation.

## Contract

- Implementations may expose `xallet_runtime_*` symbols with C linkage for
  cgo, Rust FFI, Swift, or Kotlin/NDK use. No client is required to use a C
  implementation when its native platform APIs are more appropriate.
- Every config struct starts with `size`; callers may pass an older struct and
  implementations must ignore fields beyond that size.
- JSON payloads are UTF-8, length-delimited, and versioned by their own
  `schema` field. No caller may assume NUL termination.
- Returned buffers and error strings are owned by the runtime and must be
  released with `xallet_runtime_result_free`.
- Handles are opaque and must only be used by the thread-safe operations
  documented by the implementation. `destroy` invalidates all outstanding
  buffers and the handle.
- ABI major changes require a new major version; additive functions/fields can
  use a minor version increase.

## Scope

The ABI defines the payload shapes and ownership rules for low-level runtime
integration. Each host implements discovery and lifecycle work through its
native environment: Go for server hosts, Rust for desktop hosts, Swift for
iOS link nodes, and Kotlin for Android link nodes. Identity, grants, routing,
audit, persistence, API authentication, registry parsing, and catalog
validation remain host/control-plane responsibilities.

Registry sources may use `xallet_registry_source_config_t` and return raw,
versioned bundle bytes. Each host is responsible for its own filesystem or
network access, plus JSON/YAML decoding and schema validation.

The first command/result schemas should be documented alongside the Go
implementation once the command set is selected. Keeping the transport opaque
until then prevents the C ABI from becoming coupled to today's TypeScript or
Go structs.

## Runtime inventory object contract

`xallet_runtime_inventory` returns a JSON document with schema
`xallet.runtime.inventory.v1`. Its `objects` array contains objects with
schema `xallet.runtime.object.v1`; its `layers` and `relations` arrays use
`xallet.runtime.layer.v1` and `xallet.runtime.relation.v1` respectively:

```json
{
  "id": "layer:1234",
  "kind": "layer",
  "name": "xalletd",
  "pid": 1234,
  "parentId": "process:1",
  "status": "running",
  "source": "host",
  "ownership": "observed",
  "cpuPercent": 0.0,
  "memoryBytes": 0,
  "observedAt": "2026-08-15T00:00:00Z"
}
```

`kind` is one of `layer`, `virtualizer`, `manager`, or `container`.
Layers represent execution boundaries; managers represent apps, installers, or
engines that create, supervise, or provide those layers; virtualizers represent
VM or cloud execution environments; and containers represent isolated runtime
instances. Packages are manager-owned artifacts and are represented through
manager/package records rather than as a fifth runtime object kind.
Organizers such as Terraform, Kubernetes, Cloudflare, and Vercel are
Pocket-level control-plane plugins. They reconcile runtime objects but are not
inventory objects or live Loads themselves.
`ownership` is either `observed` or `managed`; observation never
grants lifecycle control. `parentId` links a process to its host process, a VM
to its virtualization provider, or a container to its engine. Fields may be
omitted when the platform cannot provide them.

Layers are first-class execution boundaries. Objects may reference a
`managerId` and `layerId`; relations connect objects and layers with kinds
`owns`, `contains`, `parent-of`, `runs-on`, `observed-through`, or
`references`, or `manages`. Each relation may include evidence and a confidence value
(`low`, `medium`, or `high`) so inferred attribution remains distinguishable
from provider-backed ownership.
