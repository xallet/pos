# Xallet low-level runtime ABI

This directory defines the native boundary shared by `xalletd` and the Rust
desktop application. It is intentionally a small C ABI, not a second copy of
the runtime control plane.

## Contract

- `xallet_runtime_*` symbols use C linkage and are safe to call from cgo and
  Rust FFI.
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

The ABI owns low-level runtime concerns: native inventory/capability probing
and command dispatch for a runtime handle. Identity, grants, routing, audit,
persistence, and API authentication remain control-plane responsibilities in
Go. Registry sources are selected through the additive
`xallet_registry_source_config_t` contract and return the
`xallet.registry.bundle.v1` JSON document; Go still owns the source adapters.
Rust should use this boundary only when it needs to
perform the same local runtime work without going through `xalletd`.

The first command/result schemas should be documented alongside the Go
implementation once the command set is selected. Keeping the transport opaque
until then prevents the C ABI from becoming coupled to today's TypeScript or
Go structs.
