# ADR 0001: Platform extensions are a separate declarative composition plane

Status: accepted — compiled-in, process-stdio, and local process-IPC HTTP bindings complete
Date: 2026-09-08

## Context

Xallet must be a composable monitoring and control backend rather than one
large binary that bundles every provider, interface, policy, transport, or
runtime behavior. It already observes Computer software as **Packages**, with
the roles Organizer, Manager, Builder, and Worker. That vocabulary describes
the software graph on a Computer. It must not be overloaded to describe code
that extends Xallet itself.

Xallet also has several kernel concerns with different risks and lifecycles:
public API interfaces, policy evaluation, event processing, storage backends,
transports, and advisory scheduling. We need a way to declare, select, admit,
activate, observe, replace, and recover those contributions without granting
them authority merely because an artifact was discovered or installed.

The initial foundation in `backend/protocol/extension`,
`backend/extensions/host`, and `backend/extensions/httpbinding` defines strict
descriptors, selections, invocation envelopes, admission before activation,
health checks, generation fencing, and an HTTP conformance wrapper. The first
production path is now live: `xalletd` loads separate extension declarations,
persists exact selections in `RuntimeComposition`, stages and health-checks a
candidate generation, then publishes either the compiled-in or separately
supervised process-stdio/process-IPC `/v1` HTTP contribution only after
persistence succeeds. Other extension points and execution modes remain
deliberately unavailable.

## Decision

### 1. Keep Packages and platform extensions separate

A **Package** is every software unit observed on a Computer. A Package has one
or more of the product roles Organizer, Manager, Builder, or Worker. A
Container is an isolation boundary managed by a Manager, not a Package role.

A **platform extension** contributes behavior to Xallet itself. The accepted
extension points are:

- API interface
- policy evaluator
- event processor
- storage backend
- transport
- advisory scheduler

An extension is not a Package role, a Package graph edge, or a replacement for
the Package taxonomy. An extension artifact may separately be observable as a
Computer Package, but discovering it neither registers its contribution nor
permits it to run. Existing Package manifests, including the transitional HTTP
interface manifest, are not extension registrations or grants.

### 2. Model four independent concepts

Every extension design and API must keep these concepts separate:

| Concept | Meaning | Must not imply |
| --- | --- | --- |
| Contribution contract | A versioned Xallet behavior, its typed inputs/outputs, ordering, limits, allowed host operations, and errors. | A loader, an installed artifact, or a permission. |
| Execution binding | How that contribution runs: compiled-in, external process, native library, or Go loader. | The contribution contract or authority. |
| Admission and grants | The host decision that a selected implementation may run in this Node/runtime context and which scoped host operations it may request. | Entity ownership, peer membership, a user grant, or approval. |
| Managed target | A Package, Worker, Container, Node, Packet, account, or other object scoped to one invocation. | Extension identity or ambient access to other targets. |

A descriptor, manifest, installed file, or artifact digest never creates an
Entity, Profile, managing Identity, peer membership, routing authority,
permission, secret access, or approval. Invocation envelopes remain
host-generated and carry the selected contribution, generation, caller, target
identity where applicable, state revision, and deadline.

### 3. Make extension selection declarative and durable

`RuntimeComposition` owns desired backend composition. It gains a distinct
`extensions` section alongside `packages`; it must never encode extension
selection by adding a Package role, reinterpret a Package manifest, or infer a
selection from discovery.

An extension selection must name, at minimum:

- implementation ID;
- contribution ID and exact contribution contract version;
- exact execution mode;
- required versus optional semantics; and
- typed non-secret configuration.

The extension registry is a separate declarative source, with its own manifest
and schema. It declares identity/version, platforms, contribution contracts,
allowed bindings, typed non-secret configuration, artifact/binding metadata as
needed, and narrowly scoped admission metadata. Multiple declarations may use
the same driver or compiled-in factory; a new declaration does not justify a
new executable by itself.

A `process-ipc` declaration may refer to an already installed filename or a
platform-specific artifact (`os`, `arch`, `url`, `sha256`, `executable`). A
remote artifact requires SHA-256 and is downloaded into the Kernel's private
extension cache only after verification. Artifact presence still does not
select or activate it: that requires an exact `RuntimeComposition` selection.

Compiled-in declarations use a registry-only `driver` name. The Kernel
distribution registers trusted factories for those names before startup; the
manifest's implementation ID never selects a Go symbol or imports a package.
This keeps the built-in interface replaceable without adding an
implementation-specific switch to the composition path.

Selection resolution is exact. The runtime rejects unknown IDs, duplicate or
conflicting selected contributions, mismatched contract versions, unavailable
platforms, unsupported modes, invalid/unknown config, unsatisfied
dependencies, and route/host-operation conflicts before activation. It does
not use legacy aliases, loose matching, silent fallback, automatic downgrade,
or an alternate execution mode.

### 4. Initial execution support is deliberately narrow

The protocol recognizes these binding types so future implementations have a
stable vocabulary:

- `compiled-in`
- `process-stdio`
- `process-ipc`
- `authenticated-rpc`
- `native-library`
- `go-plugin`

Recognition is not operational support. This implementation slice may enable
only bindings that have a real host binding and end-to-end tests:

- `compiled-in` is supported for trusted Kernel-linked contributions.
- `process-ipc` is supported for local installed extension artifacts. The
  Kernel resolves a declared filename only from its Package layout, creates a
private endpoint, starts and handshakes the process, checks health, drains
it on replacement, and provides only a versioned invocation envelope.
  Its local transport uses bounded newline-delimited JSON frames, so a
  persistent connection preserves message boundaries across host calls.

- `process-stdio` is supported for local installed extension artifacts. The
  Kernel starts one supervised process and exchanges the same versioned
  invocation envelope over serialized newline-delimited JSON on stdin/stdout.
  Stderr is outside the protocol, and the child cannot bind a public listener
  or receive Kernel state. This binding is intended for low-rate or short
  request/response contributions; socket IPC remains the choice for
  higher-throughput or independently reconnectable processes.

The process handshake attests the selected implementation ID/version, selected
binding mode, and selected contribution contract. The Kernel independently
validates registry-only facts such as platform availability, artifact identity,
and alternate supported bindings.
- `authenticated-rpc`, `native-library`, `go-plugin`, and WASM must be
  rejected explicitly until each has its own concrete binding, lifecycle, and
  security tests.

The product direction remains to support external processes via stdio, local
IPC/RPC, and authenticated RPC, plus native dynamic libraries and the Go
standard loader. Those are future bindings, not promises of current runtime
behavior.

Native shared libraries and Go standard plugins are trusted in-process code,
not portable or sandboxed code. They require platform-specific loader and ABI
work, explicit operator trust, and a measured need. In particular, Go plugins
are platform-limited and cannot be unloaded; they must never be silently
selected in place of any other binding. The versioned native lifecycle ABI is
declared in `src/lib/runtime-abi/xallet_extension.h`; platform loaders and
contribution bindings remain unavailable until individually implemented and
tested. WASM is an exploratory additional
binding, not a shortcut to support or isolate the other modes.

### 5. The Xallet Kernel is the extension host and retains authority

The Xallet Kernel remains the owner of identity, trust, graph state, capability and
grant checks, approvals, audit, reconciliation, durable state, and plugin
supervision. It also owns every public HTTP listener, authentication, CORS,
reserved routes, approval/audit integration, and shutdown. An HTTP extension
contributes routes behind the Xallet facade; it cannot bind a public listener
or bypass the facade's policy.

For this first production slice, admission is intentionally narrow: a selected
implementation must be declared in the local extension registry and resolve to
a known compiled-in factory (or a genuinely implemented local process binding),
with an exact contract, mode, platform, and validated configuration. Anything
else is denied. This is not a substitute for a future signed-artifact trust
model; it intentionally avoids inventing one.

Extensions are scoped projects. External code communicates through versioned
protocol and IPC/RPC contracts. It must not import `backend/internal/*`,
another component's private implementation, or a direct database driver. The
database-migrator Worker remains the documented exception for schema evolution
only. Secrets remain declared capability-scoped references held by the host
secret manager or Package environment; raw secret values must not enter normal
extension payloads or logs.

### 6. Activation is transactional from the active composition's perspective

The extension host uses this lifecycle for every composition application:

1. Resolve the complete candidate composition and validate registry/schema,
   contract, mode, platform, dependencies, configuration, and conflicts.
2. Perform admission before invoking extension initialization or observation.
3. Reserve global conflicts (including HTTP route prefixes and exclusive host
   operations) before starting a candidate.
4. Activate and health-check every required candidate in an unpublished
   generation.
5. Commit a coherent durable desired/activation record at the defined commit
   point, then publish the complete healthy generation atomically.
6. Fence invocations and callbacks from prior generations.
7. Drain and stop replaced instances after publication.

If a required extension fails validation, admission, activation, health, or
the commit path, the previous active composition remains active. Optional
behavior is explicit in the selection and is published as selected-but-inactive
with a privacy-safe reason when it cannot activate; it must not turn a required
contribution into a silent absence. Cleanup failures after publication
do not reactivate replaced code, but they must be recorded through a
privacy-safe lifecycle status/audit event.

Persistence and active state have separate facts but never an unexplained
divergence. If a crash occurs before publication, recovery either resumes the
recorded candidate through the same validation/admission/health path or keeps
the previously known-good generation. A selected composition is not reported as
active until it has been recovered and made healthy. Failed persistence or
activation must leave a clear durable recovery state rather than a partially
applied in-memory configuration.

### 7. Status APIs must separate available, selected, and active state

Public and control-plane projections expose three distinct views:

- **available**: registry-declared implementation/contribution/mode/platform
  facts that passed static validation;
- **selected**: the durable composition's requested contribution and required
  semantics; and
- **active**: the currently published generation, health, timestamps, and a
  concise privacy-safe failure or lifecycle reason when needed.

These projections must omit executable paths, artifact URLs, raw configuration,
secrets, credentials, peer private material, native handles, and host-private
target details.

## First implementation: HTTP interface contribution

The first live extension point is the existing HTTP interface facade. The
`xallet.io/api-v1` declaration supports both `compiled-in` and `process-ipc`.
For the latter, `xallet-package-api-v1` is selected declaratively and runs as
an independently supervised process. It receives a bounded
`xallet.extension.ipc.v1` request and returns a bounded interface response;
the Kernel retains the listener, authentication, CORS, approvals, audit, and
the typed facade boundary.

The `process-ipc` HTTP binding is not reserved to `xallet.io/api-v1`: any
registry declaration with an admitted `api-interface` contribution and
`interface.http` host operation can use it. A contribution receives the
private typed facade endpoint only when it additionally declares
an allowed facade family such as `interface.facade.v1`; the Kernel accepts a
callback only while that exact contribution is active and only for that family.
All process-backed contribution calls pass through the host's active-generation
and admission gate; a retained runtime reference cannot bypass replacement or
revocation.

`xallet.io/api-legacy` is a separate compiled-in compatibility contribution
for the old `/api` surface. On a fresh registry-backed daemon,
`DefaultRuntimeComposition` selects only `xallet.io/api-v1`; legacy surfaces
are selected intentionally only when persisted in `RuntimeComposition`.
Interface contributions are never mounted directly by the Kernel constructor.

The host detects prefix conflicts before either conflicting extension starts.
Existing Package-manifest HTTP replacement remains a transitional seam for
existing compositions that have no extension selections. There is no automatic
translation from a Package manifest to an extension selection, and the
transition must be documented so it can be removed after equivalent extension
selections are in use.

## Implementation obligations

The work following this ADR must:

1. Add an extension manifest/schema and registry source path distinct from
   Package plugin manifests, including filesystem, bundle, and remote registry
   handling where those sources are supported.
2. Extend composition validation, cloning, persistence/recovery, mutation
   handling, and safe public projections with the distinct `extensions`
   section.
3. Implement the production admission adapter at the xalletd/runtime boundary
   and wire the host into startup and `Server.ApplyRuntimeComposition` (or the
   appropriate runtime owner).
4. Coordinate Package and extension application so required failure preserves
   the prior active composition, and fix any discarded drain/stop error path.
5. Deliver the compiled-in, process-stdio, and process-IPC HTTP end-to-end
   paths and keep current behavior when no extension is selected.
6. Update the extension plan, schemas, API documentation, and repository
   guidance when the selected behavior becomes real.

The tests must cover strict schema/descriptor validation; admission denial
before initialization; exact mode/platform/contract selection; duplicate and
conflicting contributions; route conflicts; required/optional failure;
timeout/unhealthy candidates; recovery and persistence failure; stale generation
callbacks; visible drain/stop failure; safe status projection; and authenticated
HTTP facade behavior. At minimum, run:

```sh
cd backend && go test ./protocol/extension ./transport/ipc ./extensions/host ./extensions/process ./extensions/httpbinding ./internal/runtime ./cmd/xalletd
```

plus the affected registry/schema and end-to-end tests. If an environment
restricts loopback socket binding, preserve the test and rerun it with the
necessary permission; do not weaken it.

## Consequences

- Provider-specific behavior can be installed declaratively and reused without
  bundling every implementation into the kernel.
- Extension code has an explicit contract, lifecycle, admission boundary, and
  recovery model rather than gaining accidental authority through discovery or
  process placement.
- The initial scope remains conservative. The complete dynamic-loading matrix
  is deliberately deferred until each binding is real and testable.
- Package manifests and extension declarations coexist only during a visible
  transition; they are never the same kind of record.

## Alternatives rejected

### Treat every extension as a Package

Rejected because Package roles describe observed Computer software, while an
extension is a contribution to the Xallet platform. Combining them would blur
authority, lifecycle, discovery, and selection semantics.

### Let manifests or installed artifacts activate automatically

Rejected because presence is not admission. Automatic activation would let
artifact discovery create behavior and potentially authority without an
explicit composition selection or host decision.

### Make all declared modes available now

Rejected because enum support without a real binding leads to false claims,
unsafe fallbacks, and inconsistent lifecycle behavior.

### Hand public listener ownership to HTTP extensions

Rejected because it would fragment authentication, policy, audit, reserved
routes, shutdown, and the boundary that protects Xallet's own control plane.

## Deferred work

- Authenticated-RPC binding. Process stdio and local process-IPC bindings are
  implemented and share the same admitted invocation contract.
- Native shared-library ABI and platform loader implementations.
- Go standard plugin loader support and its platform/build policy.
- WASM engine choice, host-import policy, resource controls, and lifecycle.
- Signed artifact distribution, remote trust roots, and richer operator policy.
- Additional policy, event, storage, transport, and scheduling contribution
  implementations after their contract-specific semantics are specified.
