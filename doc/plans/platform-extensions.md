# Platform Extension Contracts and Execution Plan

Status: compiled-in, process-stdio, and local process-IPC HTTP slices complete. `xalletd` now loads separate
extension registry declarations, persists exact extension selections in
`RuntimeComposition`, admits and stages a complete healthy candidate
generation, and publishes the selected `/v1` interface only after persistence.
The registry control projection distinguishes available, selected, and active
extensions without exposing configuration, paths, or secrets. Process-IPC
extensions run as Kernel-supervised local artifacts and receive bounded
versioned invocation envelopes. Native library, Go standard-loader,
authenticated RPC, WASM, and the other contribution points remain explicitly
unavailable unless noted below.

The default interface composition selects only `xallet.io/api-v1`.
`xallet.io/api-legacy` is kept as an explicit compatibility extension and is
not selected by default in new installs; operators can add it through
`RuntimeComposition` without changing daemon code.

The accepted product boundary and implementation rules are in
[ADR 0001: Platform extensions are a separate declarative composition plane](../adr/0001-platform-extension-composition.md).

## Scope and vocabulary

A **platform extension** contributes behavior to Xallet itself: an API
interface, policy evaluator, event processor, storage backend, transport, or
scheduling strategy. Its contribution contract and its execution mechanism
are separate decisions.

The Computer graph describes software Xallet observes or manages. That
software remains a Package with Organizer, Manager, Builder, or Worker roles.
Those roles do not classify platform extension points. An extension artifact
is software and may also appear in the Computer graph, but graph discovery
does not register its contributions, load its code, or authorize it.

Keep four things explicit:

- **Contribution:** the versioned behavior Xallet can invoke.
- **Implementation and loader:** the artifact providing it and how it runs.
- **Admission and grants:** whether that implementation may run and which
  scoped host operations it may request.
- **Managed objects:** any Packages, Workers, Packets, accounts, or other
  graph objects involved in a particular invocation.

One implementation may contribute several extension points. Several
declarative configurations may reuse the same implementation. Neither a new
contribution nor a configuration requires another Go binary.

Application integration is another boundary: backend and frontend/native
SDKs let other applications consume or provide Xallet capabilities. Importing
one does not enroll a Link peer or install code into `xalletd`. See the
[SDK and Extension Model](../sdk-and-extension-model.md).

## Existing seams in the current workspace

This inventory includes in-progress working-tree changes; it is not a claim
that every seam is committed, released, or verified here.

| Area | Existing evidence | Planning consequence |
| --- | --- | --- |
| HTTP interfaces | [`Plugin` and `Facade`](../../backend/interfaces/http/plugin.go), the [process adapter](../../backend/interfaces/http/process.go), and the [`xallet.interface.v1` contract](../../backend/protocol/interface/contract.go). | One presentation interface already has compiled-in and external-process implementations. It is the strongest starting example. |
| Selection | [Plugin manifests](../../backend/internal/runtime/plugin_registry.go) and [RuntimeComposition](../../backend/internal/runtime/composition.go) select implementations and capabilities. | Reuse composition/admission principles, but distinguish platform contributions from Package graph roles. |
| Process lifecycle | [ProcessPlugin lifecycle](../../backend/internal/runtime/plugin_lifecycle.go) provides start, handshake, health, bounded drain, stop, and restart behavior. | Reuse lifecycle concepts and the supervised execution infrastructure where applicable. |
| Policy | [Authorization-context construction](../../backend/kernel/authorization.go) is a pure kernel boundary. | It helps identify inputs and outputs; it is not a pluggable policy evaluator registry. |
| Events | [`PlanEventDeliveries`](../../backend/kernel/event_routing.go) separates routing decisions from delivery execution. | Add processing around a kernel-owned event pipeline without transferring grant or audit ownership. |
| Storage | [EventStore](../../backend/kernel/event_store.go), other domain store interfaces, and the [state broker](../../backend/kernel/state.go) provide internal boundaries. [ControlPlane](../../backend/internal/runtime/controlplane.go) still holds a SQL database directly. | A replaceable authority store requires more work than registering a storage surface. |
| Transport | [`PackageClient`](../../backend/transport/transport.go) separates callers from IPC/RPC implementations; an [in-memory implementation](../../backend/transport/memory/memory.go) supports tests. | Reuse the contract/binding pattern; this does not establish a dynamic loader. |
| Scheduling | [Reconciliation](../../backend/internal/runtime/reconciler.go) owns timers and bounded work. [Resolution](../../backend/kernel/resolution.go) has deterministic candidate selection. | Extract an advisory strategy contract while retaining host-owned execution and leases. |

The current [API interface manifest](../../infra/registry/plugins/xallet-api-v1.xallet.yaml)
still expresses an interface implementation using a Package role and the
Package plugin envelope. The existing `event-source`, `event-consumer`,
`storage`, and `transport` surface labels likewise do not by themselves
constitute registration APIs for the platform extension points proposed here.

No native shared-library or WASM extension loader was found in the inspected
backend. The existing Go HTTP interface is a language binding, not a portable
binary ABI. Its process adapter demonstrates shared semantics across
execution modes, not interchangeable Go objects across an IPC boundary.

## Contribution contracts

Define each contribution's input, output, ordering, concurrency, cancellation,
limits, errors, and allowed host operations before choosing a loader. Reuse
existing neutral contracts where they fit, especially `xallet.interface.v1`.
Do not make every extension implement Package apply/remove operations or
invent a Package/Worker identity for an invocation that has none.

The following contract names describe proposed responsibilities, not newly
accepted protocol identifiers.

| Extension point | Contribution | Host-owned invariant | Initial execution choice |
| --- | --- | --- | --- |
| API interface | Declare routes and translate bounded requests/responses through typed product operations. Specify streaming separately if needed. | Host owns listeners, authentication, request-bound caller identity, authorization, reserved routes, and audit. Reject overlapping route ownership before activation. | Existing compiled-in or external-process interface binding. |
| Policy evaluator | Evaluate a scoped immutable snapshot and return deny, require-approval, pass, or abstain with a safe reason. | Kernel baseline authorization is mandatory; extension pass/abstain cannot manufacture a grant or override a denial. Any deny wins; approval requirements accumulate. Ordering is explicit. | Keep mandatory kernel checks compiled in. Start rule contributions with a trusted direct binding; evaluate bounded WASM or processes against measured latency needs. |
| Event processor | Filter an explicitly selected subscription or return bounded derived events with provenance. Declare ordering and replay behavior. | Preserve canonical source events and audit. Host reauthorizes derived delivery/actions, prevents processing loops, and owns durable cursors and deduplication. Filtering cannot erase mandatory audit. | Processes for integration-heavy work; compiled-in or WASM candidates for high-frequency transforms. |
| Storage backend | Implement a specified domain persistence contract, including transactions, ordering, durability, and restart semantics. | Kernel owns state meaning and admission; a backend is a privileged data custodian, not a general extension state handle. No arbitrary SQL API for other extensions. | Keep the current store initially. Evaluate process versus trusted in-process implementation only after a complete transactional contract exists. |
| Transport | Carry framed messages or host-authorized streams through a declared protocol with bounded queues. | Kernel retains peer identity, trust, routing, replay protection, and end-to-end admission. An extension cannot label an arbitrary connection trusted. | Processes for independent protocol dependencies; built-in paths for baseline connectivity. |
| Scheduling strategy | Rank already eligible candidates or propose bounded next-run intents using host-supplied time and state revisions. | Kernel rechecks eligibility, grants, quotas, leases, and desired state before dispatch. Strategy never directly launches or reconciles work. | Trusted compiled-in or bounded WASM candidate; process execution for less frequent planning. |

The existing filesystem/Volume Packet adapter is not a kernel storage backend.
A transport contribution is also distinct from the IPC/RPC transport used to
invoke that contribution. Loading and contribution contracts have separate
version and security concerns.

For high-frequency calls, a compiled-in binding can use typed values without
serialization. It must follow the same semantics and validation as other
bindings, with copied or explicitly owned inputs rather than mutable kernel
records. Process and WASM bindings use bounded transferable data and opaque
handles. A loader need only support the contribution contracts it can safely
implement; supporting one does not imply support for all six.

## Execution mechanisms and trust

The target support matrix includes process communication over stdio, local
socket/named-pipe IPC, and authenticated RPC, plus in-process dynamic loading
through either native shared libraries or Go's standard loader. Including the
Go loader as an optional binding supersedes the earlier exclusion; it is not
the portable foundation for all extensions.

These labels describe different levels: stdio is itself a form of IPC, RPC
describes invocation semantics over a transport, and Go's loader is one form
of dynamic loading. Contribution contracts remain independent of these
bindings. Each binding explicitly declares which contracts it implements.

Current implementation status is narrower: [plugin activation](../../backend/internal/runtime/plugins.go)
accepts `stdio` and `ipc`; the [RPC transport](../../backend/transport/rpc/rpc.go)
implements the separate public Package request contract and is not a selectable
`rpc` transport in that activation path. Native-library and Go-standard
dynamic loaders are not implemented. Compiled-in interfaces already exist;
WASM remains an exploratory additional mode, not a requirement of this matrix.

The initial implementation now lives at
[`backend/protocol/extension`](../../backend/protocol/extension),
[`backend/transport/ipc`](../../backend/transport/ipc),
[`backend/extensions/host`](../../backend/extensions/host),
[`backend/extensions/process`](../../backend/extensions/process), and
[`backend/extensions/httpbinding`](../../backend/extensions/httpbinding). It
defines the descriptor, explicit selection mode, host-bound invocation
generation, admission-before-activation, health checking, bounded draining,
partial-activation rollback, and late-result fencing. The HTTP binding adapts
the compiled-in, process-stdio, and process-IPC interfaces to that same
contribution contract.
`RuntimeComposition.extensions` is persisted and selects the binding. The
Kernel resolves only a declared extension filename from its installed Package
layout, creates the private IPC endpoint, verifies the handshake, and retains
the public listener plus the typed facade callback.
The process HTTP binding is generic for admitted `api-interface`
contributions, not a special path for the v1 implementation. A process obtains
the private facade callback only when its contribution explicitly declares
an allowed facade family such as `interface.facade.v1`.
The host registry also provides the shared invocation gate: active-generation
validation and admission are rechecked before a process-backed contribution
call, and optional activation failures are projected as selected-but-inactive
with safe reasons.

For distribution, a process extension declaration can name a preinstalled
artifact or a platform artifact with `os`, `arch`, `url`, `sha256`, and
`executable`. Remote artifacts are checksum-verified and cached privately;
they remain inert until selected in `RuntimeComposition.extensions`.
Compiled-in declarations select a trusted, pre-registered `driver` name rather
than an implementation ID. This keeps registry identity as data and prevents
the composition path from growing an implementation-specific switch.

| Mechanism | Benefit | Boundary and limitation | Proposed position |
| --- | --- | --- | --- |
| Compiled-in module | Direct calls and simple deployment; existing pattern. | Shares daemon memory, privileges, and failure domain. Changing the implementation requires a daemon build/restart. | Baseline for trusted core implementations. |
| External process | Independent language/native dependencies, lifecycle, address space, and restart; communicate through stdio, local IPC, or authenticated RPC as the selected binding supports. | Same-user execution alone is not an OS privilege sandbox. Filesystem/network restrictions need enforceable OS isolation; IPC grants alone do not provide it. | Default for independently distributed extensions, with explicit isolation requirements for untrusted code. |
| Sandboxed WASM | Dynamically instantiate bounded modules with controlled host imports. | Safety depends on the engine and host imports. Resource limits, import permissions, and host-call cancellation must be implemented. It is not automatically faster than IPC. | First new-loader experiment for pure policy, event, or scheduling contributions. Engine choice remains open. |
| Native shared library | Dynamic in-process calls; useful if measured hot paths justify them. | Fully trusted daemon code: may access memory and OS privileges, corrupt state, block, or terminate the daemon. Narrow host interfaces do not sandbox it. | Optional trusted-operator mode only; defer until a measured need and an OS/ABI support plan exist. |
| Go standard loader | Dynamically load Go implementations through a Go-specific binding of supported contribution contracts. | Trusted in-process code with strict host/plugin build requirements; supported on Linux, FreeBSD, and macOS, with no Windows support or unloading. | Optional platform-limited binding; never silently select it in place of another mode. |

The Go-standard binding would use `plugin.Open` and versioned Go exports,
with matching toolchain, relevant build settings, and shared dependency
sources. Its modules cannot be closed; replacement requires a daemon restart.
See the [Go plugin documentation](https://pkg.go.dev/plugin). This is a distinct
binding from the C ABI below, although both implement Xallet contribution
semantics. Selecting one must not imply that its artifacts work with the other.

Xallet's proposed native-library binding uses an explicit, versioned C ABI
and the operating system's loader through a small native bridge in `xalletd`:

| Platform | Artifact | Runtime loading and symbol lookup |
| --- | --- | --- |
| Windows | `.dll` | [`LoadLibrary` / `GetProcAddress`](https://learn.microsoft.com/en-us/windows/win32/dlls/using-run-time-dynamic-linking). |
| macOS | `.dylib` | [`dlopen` / `dlsym`](https://developer.apple.com/library/archive/documentation/DeveloperTools/Conceptual/DynamicLibraries/100-Articles/DynamicLibraryUsageGuidelines.html). |
| Linux | `.so` | [`dlopen` / `dlsym`](https://man7.org/linux/man-pages/man3/dlopen.3.html). |

The host would load an admitted artifact, resolve a versioned entry point,
and register its contributions through that ABI. Extension code can then be
distributed independently without rebuilding `xalletd`, provided the host
already supports its contribution contract and binary requirements. Native
artifacts still need builds for each supported platform and architecture.
This binding is proposed, not implemented.

Specify buffer ownership, opaque handles, error values, threading, callbacks,
and shutdown; never pass Go-specific objects across the ABI. Dynamic loading
does not promise safe hot replacement. Treat replacement as a daemon restart
until all active calls, threads, callbacks, and owned state can be quiesced and
torn down safely for the supported binding. Process and WASM execution remain
separate options; neither is a prerequisite for native dynamic loading.

WASM execution is isolated from its embedding host through the exposed APIs;
the embedding defines what those APIs permit. See the
[WebAssembly security model](https://webassembly.org/docs/security/). The
proposed default is no ambient filesystem, network, environment, clock, random
source, or secret access. Supply only explicitly scoped imports and bounded
inputs; inspect module requirements before instantiation, including start code.

Require memory/table/stack limits, concurrency limits, and CPU interruption.
For example, Wasmtime supports fuel and epoch interruption, with different
costs and determinism properties. These mechanisms do not cancel a module
blocked inside a host call, so host functions need independent deadlines and
cancellation. See [interruption mechanisms](https://docs.wasmtime.dev/examples-interrupting-wasm.html)
and [host-call limitations](https://docs.wasmtime.dev/api/wasmtime/struct.Config.html#method.epoch_interruption).
This evidence informs requirements; it does not select Wasmtime for Xallet.

### Admission is separate from operational permission

Check artifact identity, digest, approved origin, selected mode, and operator
trust policy before running any extension code. A signature verifies origin
under a trust policy; it does not establish that the code is safe. Native
constructors and Go initialization can execute before a registration handshake.

At the protocol level, registration and loading create no Entity ownership,
peer membership, grant, or approval. Effective host access is the intersection
of declared needs, installation policy, current user grants, caller authority,
and invocation scope. Check it on every host call and before committing an
effect, including after long-running evaluation or a grant change. Keep
observe-mode limits intact; initializers cannot acquire owner-only access.

Native code admission is nevertheless an explicit decision to trust code with
the daemon's actual process privileges. Logical grants cannot constrain
malicious native code in that process. Do not offer it as a way to safely load
untrusted extensions. The same distinction applies to compiled-in modules.

Give contributions narrowly scoped host interfaces, with no raw database,
private kernel implementation, global mutable graph, or signing key handles.
Keep secrets as declared opaque references; normal contribution payloads and
logs never carry secret values. Any native action must retain kernel admission
and applicable Host Broker enforcement. An extension's identity is not the
calling peer's identity, and neither may be asserted from its own payload.

## Registration, lifecycle, and version acceptance

A proposed extension descriptor records implementation ID/version, available
contribution IDs and contract versions, typed configuration schema, requested
host operations, supported execution modes/platforms, and artifact digests.
Composition selects contributions, mode, configuration, dependencies, required
versus optional status, and explicit ordering. Granted access is host state,
never self-issued manifest data.

Use a distinct extension selection section at the existing composition root
if this proposal is accepted. Do not overload Package roles or automatically
convert observed software into selected extensions. Separately identify the
implementation, contribution, and running instance/generation. Reject duplicate
owners and dependency cycles before activating a new composition.

The proposed lifecycle is:

1. Discover and validate descriptors/configuration without executing artifacts.
2. Admit the selected artifact and mode; resolve required contributions and
   host operations. Reject unsupported versions/platforms or missing grants.
3. Instantiate through the selected loader with only initialization access.
   Handshake and validate the actual exports against the admitted descriptor.
4. Register inactive contributions, health-check them, then atomically publish
   the selected contribution set. A partial activation cannot silently omit a
   required policy or route through a different implementation.
5. Invoke with a host-bound instance identity, contribution ID, request ID,
   caller scope, state revision, deadline, and applicable target references.
6. On disable/replacement, remove admission to new calls, drain bounded work,
   invalidate old instance handles, and stop or destroy the instance where the
   execution mode supports it. Reject late effects from retired generations.
7. On failure, expose privacy-safe health/reason/counts and use bounded retries
   with backoff. Quarantine repeatedly failing artifacts; require an explicit
   recovery decision for security-sensitive contributions.

Reuse existing configured/starting/ready/stopped/failed operational projections
where practical, adding an explicit drain indicator or state only when the
contract is specified. Disable is reversible; revocation of operational
permissions remains terminal under Xallet's Permission lifecycle. Revocation
must take effect without waiting for code unloading.

The development policy is strict version acceptance: define exact supported
contract versions and required features, and reject mismatches or unknown
configuration. Update first-party producers and consumers together when a
contract changes. Do not introduce legacy aliases, silent downgrades, or
compatibility layers. Contract version, implementation version, and native
host-build/ABI requirements are separate checks. Matching a version never
grants authority.

### Failure behavior

| Failure | Required outcome |
| --- | --- |
| Required policy unavailable, invalid, or timed out | Block the affected operation. Never interpret evaluator failure as pass or silently drop it during restart. |
| API contribution unavailable | Return a bounded unavailable response for its routes; retain host security middleware and independent health reporting. |
| Event processor fails | Preserve source event and cursor; bounded retry/quarantine with idempotency and explicit replay semantics. A failed mandatory transform cannot be bypassed. |
| Authority store unavailable or inconsistent | Refuse affected operations; do not silently switch to an empty store or acknowledge uncommitted writes. Recovery must preserve authoritative history. |
| Transport fails | Mark routes unavailable and retry under bounded policy; never downgrade authentication or copy identity secrets to the extension. |
| Scheduling strategy fails | Block affected placement, or use a fallback explicitly selected by composition after kernel revalidation. Never dispatch from a stale proposal. |
| Process exits or WASM traps/exhausts its budget | Fail its active calls, fence late results, and apply required/optional policy; unrelated healthy contributions may continue. |
| Native code hangs, corrupts memory, or crashes | Assume possible daemon-wide failure. Panic recovery or a context timeout is not a containment guarantee, and an arbitrary native call cannot safely be force-stopped. |

Retries must preserve request identity and effect deduplication; cancellation
does not prove an external effect never occurred. Extension replacement must
account for already accepted Operations, durable event cursors, and leases.
After daemon restart, keep the existing interrupted-Operation behavior rather
than silently replaying side effects.

Replacing kernel persistence is deliberately late work. First specify atomic
multi-record updates, concurrency/version checks, audit coupling, replication
cursor ordering, recovery, and schema ownership. The current SQLite migration
Worker remains responsible for durable schema evolution; this proposal does
not authorize new Go migrations or direct database access by general extensions.

## Scoped projects and staged work

Keep platform implementation projects separate from the managed-software role
tree. A proposed home for new ones is `backend/extensions/<extension-id>/`.
Reuse existing scoped interface and transport projects instead of moving or
duplicating them merely for symmetry. Contribution contracts belong under
`backend/protocol/`; loader coordination is a scoped host concern; extension
author helpers belong in a deliberately named public `backend/sdk/` project.
No directories need creating until they contain real work.

These in-process contribution bindings would be a new, explicit platform
boundary. They do not relax the existing requirement that managed Package
projects use IPC/RPC and avoid kernel/private implementation imports.

- [x] Agree the platform-extension vocabulary and protected kernel invariants.
  `AGENTS.md` now separates extension contributions from Computer Package roles.
- [x] Specify one contribution descriptor and host-call envelope, plus an
  initial conformance suite. Existing HTTP compiled-in, process-stdio, and process-IPC bindings
  now register through the same descriptor, admission, lifecycle, and
  generation-fencing contracts.
- [x] Add a persisted, distinct extension-selection section to
  `RuntimeComposition`, with durable recovery semantics and a production
  authority admission implementation. Do not overload Package roles or
  reinterpret existing Package manifests as extension grants.
- [ ] Define a pure policy or event-transform contract and representative
  fixtures. Pin ordering, replay, limits, data custody, and failure behavior.
- [ ] Measure compiled-in and persistent-process paths, including batching,
  serialization, host callbacks, startup, memory, and p50/p95/p99 latency under
  realistic concurrency. Set budgets before selecting an additional mode.
- [ ] If justified, build a separately approved bounded WASM experiment for that
  pure contract. Test infinite loops, memory exhaustion, denied imports,
  blocking host calls, malformed output, revocation during calls, and restart.
- [ ] Evaluate native dynamic loading only against an unmet measured need.
  Require a trusted-code admission policy, supported OS/architecture/build
  matrix, ABI tests, and daemon-restart replacement/recovery tests first.
- [ ] Specify the optional Go-standard binding independently: exported entry
  points, supported contribution contracts, exact build requirements, supported
  platforms, and restart-only replacement. Test rejection on unsupported hosts
  and build mismatches; do not silently fall back to it from another binding.
- [ ] Extend to event pipelines, transports, and advisory scheduling using
  contribution-specific contracts. Test queue pressure, duplicates, stale
  decisions, cyclic emissions, failure isolation, and mandatory dependency loss.
- [ ] Consider authority-store replacement only after transaction and recovery
  conformance tests can exercise the complete persistence boundary.

Across modes, test composition conflicts, version rejection, unauthorized
registration/callbacks, identity spoofing, observe-mode restrictions, revoked
access, secret redaction, failed activation, draining, and late results. Run
cross-platform loader checks for every OS actually claimed as supported. A
passing shared suite establishes contract behavior; it does not make native
execution a sandbox or prove identical performance across modes.
