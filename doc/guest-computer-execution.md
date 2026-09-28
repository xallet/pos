# Guest Computer Execution

Status: implemented foundation for QEMU guests; this is the operational
reference for future virtualizer, networking, and placement work.

## Intent

A parent **Computer** owns the lifecycle and delegated execution authority for
the guest Computers created by its virtualizer Organizer. The guest is still an
independent Computer: it owns its operating system, its `xalletd`, and its OCI
runtime. The parent sends Xallet commands to that executor; it does not expose
or assume access to a guest Docker or Podman socket.

```text
parent Computer
  └─ Virtualizer Organizer
       ├─ creates-computer → guest Computer
       └─ controls-computer → guest Computer
            └─ trusted guest xalletd Sync peer on a Guest Node
                 └─ guest OCI runtime → Container Loads
```

The `controls-computer` relation is the ownership boundary. It means the
parent can create, start, stop, snapshot, enroll, place Xallet work onto, and
dispatch authorized commands to the guest. It does not mean arbitrary host
process access to guest-private state.

## Identity and state

- A guest Computer ID is Xallet-owned and deterministic:
  `computer:guest/<virtualizerLoadId>`.
- A guest Computer has no entity UUID of its own. Its parent Computer belongs
  to the parent Host Node; the guest `xalletd` later appears as a separate,
  trusted **Sync peer on a Guest Node** in the same Entity.
- `ComputerGuest.HostNodeID` is empty until enrollment completes. It is never
  guessed from a VM address or process ID.
- The parent records only the virtualizer Load, Organizer, hypervisor, lifecycle
  state, binding node ID, and observation time. It does not record guest disk
  paths, IP addresses, accounts, or OCI sockets.

Relevant code:

- `pkg/backend/internal/runtime/guest_computer.go`
- `pkg/backend/internal/runtime/virtualizer_computer_inventory.go`
- `pkg/backend/internal/runtime/routing_types.go`

## QEMU bootstrap and admission

### Parent boot sequence

When a QEMU virtual-machine Load starts and the parent has a configured control
advertise URL, `xalletd`:

1. observes the guest as `starting`;
2. creates a one-time, Sync-peer guest enrollment token (ten-minute TTL);
3. writes the JSON bootstrap with mode `0600` at
   `loads/virtual-machines/<loadId>/guest-enrollment.json`;
4. passes only that **file path** to QEMU through:
   `-fw_cfg name=opt/xallet/guest-enrollment,file=<path>`.

The token is not copied into a workload manifest, Process/Load state, QEMU
arguments, Computer inventory, or logs.

### Guest boot sequence

At startup, a guest `xalletd` reads the bootstrap from:

1. `XALLET_GUEST_ENROLLMENT_FILE`, when explicitly set; or
2. `/sys/firmware/qemu_fw_cfg/by_name/opt/xallet/guest-enrollment/raw` for a
   QEMU Linux guest.

The guest uses its own persisted Ed25519 node key to sign the one-time pairing
claim. It does not receive or reuse the parent node key.

### Admission result

The parent verifies the token, claim signature, entity, Guest Node / Sync peer topology, and
the exact guest/parent identifiers. It then:

1. promotes the claimed node from `paired` to `trusted`;
2. binds that node to the exact guest Computer;
3. accepts the guest's signed, privacy-safe Computer/OCI inventory; and
4. removes the parent-side bootstrap file.

The guest’s initial inventory is submitted through the enrollment path so the
parent can resolve its OCI engine without inferring any network address.

## APIs

Guest IDs must be URL path-escaped because their normal form contains `/`.

| API | Owner | Purpose |
| --- | --- | --- |
| `POST /api/nodes/{parent}/computer/guests/{guest}/enrollment` | parent | Create and return a one-time bootstrap. |
| `POST /api/pairing/claim` | guest | Submit the signed Guest Node / Sync peer enrollment claim. |
| `POST /api/nodes/{parent}/computer/guests/{guest}/inventory` | guest | Submit signed observed guest inventory after admission. |
| `POST /api/nodes/{parent}/computer/guests/{guest}/bind` | parent | Explicit/manual binding path for a pre-existing trusted guest Sync peer. |
| `GET /api/nodes/{parent}/computer/guests/{guest}/oci/{engine}` | parent | Explain guest OCI resolution without starting a Load. |
| `PUT /api/loads/{load}/placement` with `guestComputerId` | parent | Pin an OCI Load to that guest’s trusted Sync peer and selected engine. |
| `POST /api/loads/{load}/desired` | parent | Run or stop the already placed Load through normal signed remote command delivery. |

The enrollment claim and signed inventory endpoints are allowed through the
control-auth wrapper because they authenticate themselves with a single-use
token/signature or the admitted guest’s key. Creating an enrollment token is a
normal parent control-plane mutation and remains subject to parent control
authorization.

## Placement and command flow

```text
Parent selects guest Computer
  → resolve guest trusted node + fresh OCI inventory
  → persist LoadPlacement(targetNodeId, guestComputerId, engineId)
  → authorize requested start/stop action
  → revalidate parent ownership at dispatch
  → signed, idempotent remote command to guest xalletd
  → guest OCI Manager starts/stops the Container Load
  → observed state and logs return through normal Xallet runtime paths
```

Dispatch-time revalidation is mandatory for a placement with
`guestComputerId`. Xallet blocks the command if the guest is stopped, unbound,
rebound to another host, untrusted, stale, or no longer exposes the selected
OCI engine. It must never fall back to a different compatible host, because a
replacement Computer requires an explicit new placement decision and approval.

## Adapter status

| Virtualizer | Guest observation | Bootstrap provisioning | Guest execution |
| --- | --- | --- | --- |
| QEMU | Implemented | Implemented via `fw_cfg` | Implemented once guest `xalletd` is enrolled and advertises `runtime.load.control`. |
| Apple Virtualization (`vz`) | Observed | Config-drive adapter still needed | Uses the same enrollment/placement protocol once bootstrapped. |
| Lima, UTM, OrbStack, WSL | Observed where available | Provider-specific config-drive/cloud-init/agent adapter still needed | Uses the same enrollment/placement protocol once bootstrapped. |

Every adapter must deliver the same short-lived bootstrap JSON through a
guest-only channel. Do not add a token to registry YAML, generic environment
inventory, or a command argument. A future SSH, vsock, or hypervisor guest
agent is an additional Manager capability for repair/bootstrap; it must not
replace signed Xallet workload delivery as the normal OCI control path.

## Tests and change checklist

Primary coverage:

- `pkg/backend/internal/runtime/guest_computer_test.go` — observation, trusted
  binding, guest OCI placement, and ownership invalidation after guest stop.
- `pkg/backend/internal/runtime/guest_enrollment_test.go` — enrollment claim,
  inventory admission, QEMU firmware bootstrap, token non-exposure, and
  cleanup.
- `pkg/backend/internal/runtime/runtime_inventory_test.go` — signed remote-load
  command scoping and placement identity.

For any guest-runtime change, run:

```sh
cd pkg/backend && go test ./internal/runtime ./cmd/xalletd
```

Before extending the feature, preserve these invariants:

1. Parent ownership is explicit and auditable.
2. Guest execution is an exact binding, never address guessing or scheduler
   fallback.
3. Enrollment secrets are one-time and absent from observed state.
4. Guest inventory is signed and privacy-safe.
5. The guest OCI runtime is controlled by guest `xalletd`, not a parent socket
   assumption.
