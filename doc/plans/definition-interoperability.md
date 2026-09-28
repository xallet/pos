# Pocket Definition Interoperability

Status: confirmed product direction — extension-distributed definition support;
contribution contracts, execution bindings and compatibility levels remain proposed
Research date: 2026-09-28

## Product Direction

Let users bring existing definitions into Xallet without rewriting them in a
new workflow language. Support for Compose, Dev Containers, GitHub Actions,
Servflow and other formats comes from independently distributed extensions
that a host installs/imports and explicitly selects. These integrations, their
format-specific parsers, and their execution engines are not bundled into or
required dependencies of Xallet core.

Keep the original files authoritative. A selected extension understands the
definition and supplies the default Pocket plan, dependencies and bindings.
Xallet supplies the generic Pocket model, placement, identity, grants,
approvals, resource bindings, lifecycle visibility and audit. Extensions reuse
upstream parsers and execution engines where practical.

The default experience is **create a Pocket from this definition**, not
manually rewrite it as a Xallet manifest. Starting that Pocket uses the normal
admission path, existing grants and any required approvals. "Default" describes
the creation experience after the user selects the definition; it does not mean
all format extensions ship with core, or that discovering a file executes it.

This does not replace the active Pocket contract or claim compatibility with
any complete external specification. An internal admission plan is still
necessary; a new user-authored workflow DSL and a universal workflow executor
are not prerequisites.

## Extension Ownership and Creation Flow

- **Core:** generic extension hosting and selection, Pocket validation and
  state, policy, placement, Operations, supervision and audit. Core has no
  built-in list of supported definition formats or format-specific dispatch.
- **Definition extension:** format recognition and parsing, compatibility
  checks, default Pocket planning, source diagnostics, and declared engine or
  Package requirements. Installing another extension adds another supported
  definition format without rebuilding Xallet core.
- **Execution dependency:** an existing Package adapter or separately supplied
  upstream engine performs the work through its supported execution boundary.
  An engine may be observed as a Computer Package; that is distinct from the
  extension contributing behavior to Xallet itself.

The proposed flow is:

1. The host installs/imports and selects a compatible extension.
2. A user or authorized caller asks to create a Pocket from a definition.
3. The selected extension returns a default Pocket plan and any unresolved
   inputs or dependencies. Conflicting extension matches require an explicit
   selection, not a silent choice.
4. Xallet validates the plan and resolves placement and authority, requesting
   only missing bindings or required approvals.
5. Xallet creates and starts the Pocket through the selected execution
   providers. A preview is available, but a separate confirmation is not
   mandatory when the request and existing grants already authorize execution.

This needs a versioned definition-to-Pocket contribution contract and a tested
external execution binding. Neither is implemented by this document. Follow
[ADR 0001](../adr/0001-platform-extension-composition.md) for the distinction
between contribution, binding, admission and managed target; adding this
contribution requires an explicit extension-contract evolution. The initial
host's `required: true` restriction applies to selected contributions, not to
shipping every format extension as a mandatory core component. The existing
compiled-in HTTP binding is not a substitute for external distribution.

## Four Complementary Definition Types

| Definition | Describes | Proposed extension responsibility |
| --- | --- | --- |
| Docker Compose YAML | Service topology, networks, volumes, configs, secrets | Resolve a supported subset into Pocket container Items and resource bindings. |
| Dev Container JSON/JSONC | Workspace environment, Features, development lifecycle | Enrich a selected container Item; resolve referenced Compose services without duplicating them. |
| GitHub Actions YAML | Event-triggered jobs, steps, dependencies and execution context | Delegate to an appropriate runner, or translate an explicitly supported subset into admitted work. |
| Servflow YAML | Request-driven action graphs, conditions, integrations and responses | Run the native engine as a managed service; bridge selected actions into Xallet-authorized Operations. |

These are not four interchangeable job DAG formats. Compose expresses desired
service topology, Dev Containers expresses development lifecycle, Actions
expresses bounded jobs, and Servflow expresses request execution.

The [Compose application model](https://docs.docker.com/compose/intro/compose-application-model/)
already separates services from networks, volumes, configs and secrets. The
[Dev Container specification](https://github.com/devcontainers/spec/blob/main/docs/specs/devcontainerjson-reference.md)
explicitly supports selecting a Compose service through `dockerComposeFile`
and `service`. Xallet should preserve this relationship rather than invent
another composition format for users.

## Reuse Before Reimplementation

Use the selected extension to resolve source files, validate supported behavior, report
required capabilities, and propose resource bindings. Preserve source locations
and digests so a plan can be traced back to the selected definitions. Local
paths and sensitive interpolation inputs stay within the responsible adapter;
public plans and audit must not expose resolved secret values.

Two execution strategies may coexist, but each resource has one lifecycle owner:

- **Translated:** Xallet owns lifecycle through its existing Package adapters.
  An upstream parser can supply the source model. For Compose,
  [compose-go](https://github.com/compose-spec/compose-go) is a candidate loader;
  using it does not itself provide complete runtime compatibility.
- **Delegated:** a managed upstream engine owns its internal execution. Xallet
  owns admission and supervision of that engine and observes its reported
  state. Any Compose or Dev Container CLI delegation must avoid concurrent
  reconciliation of the same containers by Xallet's native controller.

For either strategy, classify each requested feature as supported, delegated,
or unsupported. Reject unsupported execution semantics during planning; do not
silently flatten conditions, skip lifecycle hooks, or weaken isolation.

Format-specific parsing and mapping code belongs to the independently
distributed extension, not clients, kernel internals or a core-linked provider
catalog. Generic authoring helpers may live in public SDKs. Use public
SDK/protocol boundaries; add a separate execution Package process only when
execution, dependencies, lifecycle or privileges require it. An extension is
not a Package role, and a new syntax does not require a new engine executable.

## Servflow Findings

Inspected upstream revision:
[`dbf81f9d72a4363a3405d02680aedb0ce0249746`](https://github.com/Servflow/servflow/tree/dbf81f9d72a4363a3405d02680aedb0ce0249746).
Source was inspected, not built or executed.

- The repository publishes **ServFlow Engine**, distinct from the broader
  ServFlow product. Its README identifies the binary as `servflow-engine` and
  the image as `servflow/servflow-engine`.
- Its [configuration contract](https://github.com/Servflow/servflow/blob/dbf81f9d72a4363a3405d02680aedb0ce0249746/pkg/apiconfig/apiconfig.go)
  includes HTTP entrypoints, actions with next/failure transitions,
  conditionals, responses, integrations and MCP tool configuration.
- The [server engine](https://github.com/Servflow/servflow/blob/dbf81f9d72a4363a3405d02680aedb0ce0249746/pkg/engine/server/engine.go)
  exposes an HTTP handler, secret-storage and workspace hooks. Its source
  explicitly leaves registration of the agent/LLM action to the host product.
  Do not infer that the standalone engine contains the full product's agent
  features.
- Its [plan implementation](https://github.com/Servflow/servflow/blob/dbf81f9d72a4363a3405d02680aedb0ce0249746/pkg/engine/plan/plan.go)
  dispatches background work using in-process goroutines. This is not evidence
  of durable, restart-resumable workflow execution.
- The pinned [README](https://github.com/Servflow/servflow/blob/dbf81f9d72a4363a3405d02680aedb0ce0249746/README.md)
  says MIT, while the pinned [LICENSE](https://github.com/Servflow/servflow/blob/dbf81f9d72a4363a3405d02680aedb0ce0249746/LICENSE)
  declares AGPLv3. Clarify the discrepancy before deciding how to bundle, link,
  or redistribute it. A separate process is not a licensing determination.

The Servflow extension should initially use an isolated, managed engine
dependency, subject to resolving the license question. Do not embed that
engine in Xallet core. Keep its graph evaluation native. Bind ingress,
integrations and selected Xallet actions through explicit adapters; do not
turn every HTTP request or graph node into a permanent Pocket Item.

An action awaiting user approval should return or persist an Operation handle
through a supported asynchronous contract, not require an HTTP request to stay
open indefinitely. Retrying after interruption must account for completed
external effects; engine restart is not permission to replay the whole graph.

## Authority and Semantic Boundaries

Importing a definition never creates grants or enrolls a peer. Requested
capabilities are inputs to Xallet admission, not authorization. GitHub's
[`permissions`](https://docs.github.com/en/actions/reference/workflows-and-actions/workflow-syntax#permissions)
controls `GITHUB_TOKEN` access; it is not a Xallet Permission declaration.

Authorizing a runner's launch does not mediate all descendant shell commands,
HTTP calls or database writes. Native Xallet actions must retain Host Broker
enforcement; delegated execution needs an explicitly scoped isolation and
credential boundary. A sensitive action bridge must obtain Xallet admission
for that action, not rely solely on approval to start the engine.

Use capability-scoped secret references and the existing runtime secret-delivery
contract where applicable. Do not put per-operation secret values into imported
Pocket intent, normal Package messages, logs or public execution projections.

Preserve source-specific behavior: Compose readiness and external-resource
ownership; Dev Container host versus container hooks and attach lifecycle;
Actions expressions, contexts, outputs and runner requirements; Servflow
failure transitions and request/response behavior. Unsupported differences
must remain visible. Client closure must never stop or uninstall `xalletd`.

## Composed Pocket Example

A repository could supply four explicitly selected definitions:

1. `compose.yaml` declares an API service, worker, database and durable volumes.
2. `.devcontainer/devcontainer.json` selects the existing workspace service
   and adds development tools and lifecycle commands.
3. Servflow configuration gives the API service its webhook and action behavior.
4. `.github/workflows/check.yml` supplies the selected test workflow.

The selected extensions contribute to one plan without duplicating shared
services. Xallet validates that plan, explains placement and requested access,
then admits the selected work. File discovery alone does not authorize running
hooks, workflows or services. Development and production selections may create
different Pockets; sharing a repository does not imply sharing credentials or
mutable resources.

## Inter-Pocket Composition

Pockets can cooperate without becoming one Pocket or sharing one execution
engine. A Pocket retains its own desired outcome, lifecycle and access
boundaries while exposing declared endpoints or supported actions to selected
consumers. Its source definition format is not a communication protocol:
Pockets created by different extensions can communicate when their exposed
interfaces are compatible.

For example, a Servflow-backed webhook Pocket could request a check from a
GitHub Actions-backed Pocket, which calls an API hosted by a Compose-backed
Pocket. That is a proposed composition example, not a claim that these
extensions or cross-engine action bridges are already implemented.

Extensions map native definitions to exposed endpoints, supported operations
and explicit consumer bindings. Xallet owns policy, routing admission and
connection lifecycle; selected gateways and execution providers carry the
traffic. Format-specific protocol conversion stays in extensions or their
execution dependencies, not in the kernel. Events and callbacks may use a
declared provider; this direction does not require a built-in universal message
bus or a new language shared by every engine.

Connections must not imply shared credentials, unrestricted account access,
shared storage or ownership of the other Pocket's lifecycle. Same-Entity
membership alone is not a grant. Explicit dependency policy determines whether
an unavailable provider blocks a consumer; connection is not automatic joint
startup, shutdown or retry of completed external effects.

Use the existing [XNI endpoint and route boundary](../pockets-runtime-interfaces.md#xni--xallet-network-interface)
where supported. Current gateway and distributed-Item routes provide a
foundation, not universal inter-Pocket RPC, durable event delivery or arbitrary
cross-host protocol support. New protocols or invocation bridges require their
own supported provider and compatibility tests.

## Existing Foundation and Proposed First Slice

The repository already has managed OCI composition in
`pkg/backend/internal/runtime/pocket_composition.go`, documented in
[Managed OCI Applications](federated-compose.md). That implementation uses
Xallet's own contract; it is not evidence of arbitrary Compose-file support.

`pkg/backend/internal/runtime/devcontainer.go` lowers the manifest's
`DevContainerSpec` into Pocket execution. The current type lacks the Compose
selection fields, and its lifecycle lowering should be audited against the
upstream specification before claiming general Dev Container compatibility.
Its current kernel location is migration context, not the intended home for
new format integrations; format-specific behavior should move behind the
extension boundary while generic execution remains reusable.

The recommended first slice is the generic contribution contract and external
binding, demonstrated by a **separately distributed Compose extension**. Start
with a read-only import preview, then complete default Pocket creation and
admitted execution of a documented subset. A Dev Container extension can add
workspace service selection through explicit composition with that provider.
Test core operation without either extension, install/select behavior, missing
dependencies, merge/interpolation behavior, resource ownership, lifecycle
conditions, repeat application, and unsupported-property diagnostics. Treat
source changes as a new plan, not automatic authority to execute.

Evaluate a Servflow extension with a small native-engine integration after
clarifying licensing. A GitHub Actions extension can supply runner delegation
or a bounded translation subset with its own compatibility tests. No format
integration becomes a built-in core requirement. Do not advertise full
Actions execution, durable Servflow workflows, or cross-engine Compose
equivalence until demonstrated.
