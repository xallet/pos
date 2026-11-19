# Workload and WorkFlow adoption assessment

Status: proposed integration plan. Source: this Xallet repository. The external
components are [workload](https://github.com/webong/workload) and
[WorkFlow](https://github.com/webong/workflow).

Tracking: [Xallet adoption](https://github.com/xallet/pos/issues/1),
[Workload restart ownership](https://github.com/webong/workload/issues/1), and
[WorkFlow external-host contract](https://github.com/webong/workflow/issues/3).

## Component boundaries

Xallet owns Entity and peer identity, desired state, placement, grants,
approvals, audit, Package selection, Host Broker admission, routing, secret
custody, and durable product projections. An external library must not acquire
those responsibilities merely because Xallet uses it.

Workload is the Go execution component for one assigned long-running instance:
start, readiness, observation, replacement, recovery, and confirmed shutdown.
Its consumer supplies assignments and lease deadlines and owns exclusive
controller authority. WorkFlow is the PHP component for a versioned sequence of
steps, deferred callbacks, retries, and progress. Its host authorizes and
performs effects, persists state, and schedules work. Neither component should
depend on Xallet types or its database.

The intended composition is:

```text
Xallet control plane: policy, placement, authorization, state, audit
  -> Xallet Package/Host Broker adapters
     -> workload: long-running instance mechanics
     -> WorkFlow: multi-step run evaluation
```

## Inventory and disposition

| Xallet source | Reusable behavior | Disposition |
| --- | --- | --- |
| `pkg/backend/internal/runtime/reconciler.go`, `supervisor.go`, `kernel/worker_reconciliation.go` | Polling, health, restart and recovery decisions | Keep the product policy in Xallet. Delegate execution mechanics only after one layer owns each restart decision. |
| `pkg/backend/internal/runtime/managed_process.go` and `components/workers/process-runner/` | Process handle, observation, stop and restart mechanics | Candidate for Workload-backed Package adapter on supported platforms. Keep Xallet's typed process contract and Host Broker permit check at the Package boundary. |
| `pkg/backend/internal/runtime/application_controller.go` and `oci_package_engine.go` | Container creation, readiness, replacement and cleanup | Pilot a simple, stateless Docker Load. Retain Pocket dependency ordering, networks, volumes, routes, Xallet IDs, and OCI Package IPC in Xallet. |
| `pkg/backend/internal/runtime/load_plan.go` | Dependency graph, step progress and ordered execution | Candidate for a WorkFlow-backed plan runner. Keep Xallet task actions and authorization in Xallet adapters. Existing plans have no durable WorkFlow run identity or callback protocol. |
| `pkg/backend/internal/runtime/builder_installer_organizer.go`, `pocket_command_organizer.go` | Multi-step installation and command plans | Candidate consumers after the plan runner works. Execute native actions only through their selected Packages and exact Host Broker permits. |
| `pkg/backend/internal/runtime/operations.go`, approval and permission stores | User-visible action status, approval, restart recovery | Remain Xallet-owned. WorkFlow step state can inform an Operation but cannot replace an approval or grant. |
| `pkg/backend/internal/runtime/worker_handoff.go`, placement and routing code | Cross-node movement, fencing, route publication | Remain Xallet-owned. Workload leases alone do not prove old-instance termination or authorize failover. |

This is primarily **adoption through adapters**, not copying Xallet files into
the libraries. Both libraries already implement much of the generic behavior.
Only a capability missing from their neutral contracts should be contributed
upstream, with a library-level test that does not import Xallet.

## Contract gaps to close before replacing a production path

1. **One restart owner.** Workload restarts a running assignment after exit;
   Xallet has `never`/`on-failure`/`always` policy, retry limits, health
   thresholds, backoff, and quarantine. A Xallet adapter must translate an
   authorized desired instance into Workload's assignment model without
   allowing Workload to restart after Xallet has withdrawn permission. The
   pilot needs an explicit decision on which layer applies retry policy.
2. **Exact Package authority.** Workload's built-in local and Docker drivers
   act on the OS directly. Production Xallet actions must pass through selected
   Packages and Host Broker permits. Use a Xallet-specific Workload driver or
   keep the existing Package lifecycle; do not call a built-in driver from
   `xalletd` to bypass admission.
3. **Execution coverage.** Workload currently supplies local Linux/macOS,
   Docker, and Kubernetes drivers. Xallet also supports Windows process
   actions, Podman, Apple Container, VMs, and richer Pocket container settings.
   Those paths stay on their current adapters until equivalent behavior is
   represented and verified. One assignment represents one instance, so
   Xallet expands replicas and keeps their stable IDs.
4. **Lease and recovery authority.** Every Workload `Manager.Apply` assignment
   needs a future deadline. Xallet must derive it from durable, scoped
   authority, renew it explicitly, preserve old deadlines on read failure,
   and confirm shutdown or fence the old owner before reassignment. A failed
   stop must retain the ownership record and withdraw endpoints.
   `Manifest.Version` is a string and placement revision tracks placement,
   not necessarily the execution specification. The adapter needs a separate
   persisted, positive launch revision rather than silently reusing either.
5. **Language and persistence boundary.** WorkFlow core is PHP. The Go daemon
   should invoke a selected, versioned WorkFlow Package or independently
   deployed private RPC service, not embed PHP or call its example server as
   an implicit kernel dependency. Xallet owns the run-to-Operation mapping,
   step authorization, callback authentication, and durable outbox/claim
   policy. New SQLite schema belongs to the database-migrator Worker.
6. **Plan semantics.** `ReconcileLoadPlan` currently executes a fresh ordered
   list until the first non-ready result. WorkFlow requires a unique run ID,
   pinned definition, persisted state, and attempt/event IDs for deferred
   completion. The conversion must retain existing approval and permission
   statuses, and must not replay an already-performed native effect after a
   crash.

## First vertical slices

### 1. Workload-backed stateless Docker Load

Choose one existing single-replica Load with no volumes, route credentials,
special device permissions, or custom engine features. Keep Xallet's desired
state, placement, authorization, and observation record. Add a scoped adapter
that converts its stable Load/replica ID, persisted launch revision, and bounded
lease to a Workload assignment, and maps observations back through the
existing typed Package contract. The execution driver must call the selected OCI
Manager Package. Run the old and new paths behind a selection flag for the
pilot only; never run both controllers for the same Load.

Acceptance: start and ready endpoint; revision replacement; daemon and Package
restart adoption without duplicate containers; lease expiry; failed stop with
no new replacement or advertised endpoint; foreign-resource preservation; and
the existing Xallet approval, audit, and secret-boundary tests.

### 2. WorkFlow-backed installer plan

Use one `scriptedBuilderInstallPlan` path after defining a versioned
`xallet.workflow.v1` Package contract. Give each plan invocation a stable run
ID and definition snapshot. Map `detect`, approved `install`, and `verify` to
steps. Xallet checks approval and dispatches each effect to its selected
Manager or Worker Package. A deferred approval completes only with the run,
step, attempt, and event IDs; resuming then evaluates the next step. Persist
state and an effect outbox before dispatch. Keep the existing public Load and
Operation projections by translating the saved flow state.

Acceptance: approval pending and approved; duplicate and stale callbacks;
restart between dispatch and completion; definition changes during an active
run; retry after a blocked Operation; and proof that an unauthorized step never
reaches the Host Broker or Package.

## Order of work

1. Specify the two Xallet adapters and their versioned wire contracts, with a
   field-by-field mapping from current Load/plan state.
2. Run each pilot in isolation with its old path disabled for the selected
   subject. Record behavior differences before broadening support.
3. Extend a neutral library contract upstream only where a pilot proves a
   missing generic capability. Keep Xallet-specific adapters in scoped Xallet
   Package projects.
4. Expand engine and flow coverage only after recovery, authorization, and
   state migration are verified. Remove duplicate Xallet mechanics per path
   once the replacement is active and tested.

No runtime migration or library publication is implied by this assessment.
