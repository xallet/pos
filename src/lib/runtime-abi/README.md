# Xallet low-level runtime ABI

This directory defines the language-neutral runtime contract shared by Go,
Rust, Swift, and Kotlin hosts. It is intentionally a small C ABI, not a
second copy of the runtime control plane or a mandatory native implementation.

`xallet_extension.h` separately defines the native platform-extension ABI.
It is for explicitly trusted, in-process libraries only: descriptor discovery,
instance lifecycle, and buffer ownership cross this boundary. The Kernel still
owns admission, configuration validation, contribution contracts, identity,
permissions, audit, and every host operation. Declaring this ABI does not make
`native-library` selectable until each platform loader and contribution binding
is implemented and tested.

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

## Runtime inventory contract

`xallet_runtime_inventory` returns a JSON document with schema
`xallet.runtime.inventory.v1`. Its `packages`, `workers`, `containers`, and
`relations` arrays use `xallet.runtime.package.v1`,
`xallet.runtime.worker.v1`, `xallet.runtime.container.v1`, and
`xallet.runtime.relation.v1` respectively:

```json
{
  "id": "package:worker/xalletd",
  "name": "xalletd",
  "roles": ["worker"],
  "status": "running",
  "observedAt": "2026-08-15T00:00:00Z"
}
```

Every observed software unit is a Package with one or more roles: `organizer`,
`manager`, `builder`, or `worker`. A Worker is an active instance of a Worker
Package. A Container is a Manager-created isolation boundary and is not a
Package role. Virtualizers are Organizer and Manager Packages.
Organizers such as Terraform, Kubernetes, Cloudflare, and Vercel are
Pocket-level control-plane plugins. They reconcile Packages, Workers, and
Containers but are not inventory objects or live Loads themselves.
`ownership` is either `observed` or `managed`; observation never
grants lifecycle control. Workers reference their Package and, where
applicable, their Container; Containers reference the Manager Package that
created them. Fields may be omitted when the platform cannot provide them.

Relations connect Packages, Workers, Containers, installation observations,
and guest Computers with kinds such as `coordinates`, `hosts`, `runs`,
`creates`, `contains`, and `provides`. Each may include evidence and a
confidence value (`low`, `medium`, or `high`) so inferred attribution remains
distinguishable from provider-backed ownership.
