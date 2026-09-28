# Xallet API v1

`xallet.io/api-v1` is Xallet's product interface contribution. Its
registry-backed default is a compiled-in extension; a composition may instead
select its separately supervised `process-ipc` artifact. Both bindings present
one product-level HTTP API to mobile, CLI, browser-link, agent, and trusted
remote clients. The retired `/api` compatibility interface is no longer
registered or distributed.

The daemon owns the HTTP listener, TLS, CORS, bearer-token checks, and audit
boundary. The plugin only presents product views through a narrow internal
facade; it cannot access an engine socket, the control-plane database, a
provider credential, or an unredacted host observation.

## Computers and peers

At the runtime boundary, a Computer-level Node can have an `xalletd` Main peer
(Host Node) or Sync peer (Guest Node). Desktop, browser, and mobile clients are
Link peers attached through a Node. `/v1` deliberately presents these as
Computers, Connections, Capabilities, and Activity—not as provider mechanics.
Low-level Node/Peer synchronization remains a separate versioned transport
contract rather than a product HTTP collection. Its HTTP-carried peer gateway
uses the `/rpc/xallet.peer.v1/route-leases/...` namespace. Signed pairing
claims and Guest inventory reports use `/rpc/xallet.peer.v1/...`; signed Link
command polling uses `/rpc/xallet.link.v1/commands/...`; signed snapshot
handoff callbacks use `/rpc/xallet.storage.v1/volumes/...`. These are protocol
transports, not public product collections.

The machine-readable contract is available from every daemon at:

```text
GET /v1/openapi.json
```

The Computer resource mirrors the product hierarchy directly:

```text
GET /v1/computers/{id}
  ├─ packages[]  installed or available software definitions
  ├─ packs[]     active worker and container runtime units
  ├─ packets     volumes, networks, and peripherals
  └─ relations[] provides/requires/hosts/creates/contains/observes/uses
```

Use `/packages`, `/packs`, and `/packets` beneath the Computer when a client
needs one branch. Package and Pack resources also expose a nested `/packets`
collection derived from their `uses` relationships. There are no parallel
public Worker or Container collections: `worker` and `container` are Pack
kinds.

## Headless CLI

The shipped `xallet` command is the reference headless client. It is a thin
consumer of this `/v1` contract—not another daemon, a provider tool, or a
database client. It works with a local runtime by default:

```sh
cd pkg/backend
go run ./cmd/xallet status
go run ./cmd/xallet entity create
go run ./cmd/xallet computers list
go run ./cmd/xallet packages list
```

It emits JSON for both interactive inspection and automation. Use
`XALLET_URL` to select a trusted remote daemon. For a protected non-loopback
daemon, provide `XALLET_TOKEN` or `XALLET_ADMIN_TOKEN`; the command passes it
as a bearer credential and leaves listener, TLS, CORS, approval, and audit
policy with `xalletd`.

Use `xallet --token-file PATH COMMAND` to read a bearer token from a private
single-line file instead of a command argument or environment variable. The
file overrides token environment variables, is bounded to 16 KiB, and cannot
be combined with `--token`. Keep it protected using the host's file permissions.

For existing recovery material, `entity create --recovery-phrase-file PATH`
and `--recovery-passphrase-file PATH` read private text files instead of putting
secrets in command arguments or shell history. Each input is limited to 16 KiB;
one final newline is removed, while passphrase spaces are preserved. File and
literal options for the same value are mutually exclusive. Explicit file input
overrides the passphrase environment variable. Protect the files with OS
permissions and keep recovery backups offline. File input does not protect
against a compromised user account, and creation output can itself contain a
new recovery seed—do not send it to shared logs.

The CLI permits plain HTTP only for literal loopback addresses or `localhost`;
remote URLs require HTTPS. Base URLs cannot contain embedded credentials,
queries, or fragments. API redirects are not followed, including redirects to
another port on the same host, so credentials and action bodies stay with the
configured endpoint. Responses larger than 4 MiB are rejected explicitly.

For an approval-required action, use `xallet permissions list` and
`xallet permissions show PERMISSION_ID` to inspect the pending request, then
explicitly `approve` or `reject` that ID. Standing permissions support `enable`,
`disable`, and terminal `revoke`. Each mutation posts to the existing permission
action endpoint and prints its durable Operation; use `operations show` or
`operations wait` to inspect the outcome. The CLI never automatically approves
a blocked Pocket or bypasses the daemon's ownership and authorization checks.

Pocket intent stays declarative. Submit one JSON or YAML Pocket document. The
CLI translates the `xallet.io/v1alpha1` / `Pocket` envelope's `metadata` and
`spec` into the public API's `id`, `name`, `composition`, and `items` fields;
files already using those API fields are also accepted. Multiple YAML documents
are rejected before submission. Creation returns the Pocket; starting it returns
an Operation to inspect:

```sh
go run ./cmd/xallet pockets apply ./jangolova-pocket.yaml
go run ./cmd/xallet pockets start jangolova-browser-workspace
go run ./cmd/xallet operations show OPERATION_ID
go run ./cmd/xallet operations wait OPERATION_ID --timeout 5m
```

An edge Item selects a registry Service through its `source`. The Service
defines the reusable runner and the Manager or Organizer that can carry out
the work; the Item does not define a host command or provider implementation.
Core Items such as Network, Storage, and Display are portable foundations and
do not need a Service. A configured runtime blocks an edge Item whose Service
is absent instead of inventing a direct-execution runtime. The unconfigured
development runtime may use its explicitly documented local fallback.

`operations wait` polls until completion or an attention state. It prints the
final Operation as JSON and exits successfully only for `completed`; blocked,
approval-required, failed, and cancelled Operations return a nonzero exit.
The default wait limit is five minutes. A timeout ends the local wait without
cancelling the remote Operation; inspect it again with `operations show`.

Run `xallet help` for the complete supported command surface. Build a portable
client artifact at `dist/<os>-<arch>/xallet` with `npm run build:cli`.

## Conventions

- The default local URL is `http://127.0.0.1:8090`.
- A single-object response is `{ "data": { … } }`; a collection is
  `{ "data": [ … ], "nextCursor": "…" }`.
- Errors are `{ "error": { "code", "message", "details" } }`.
- Actions return `202 Accepted` and a durable Operation. Read
  `GET /v1/operations/{id}` until it reaches `completed`, `blocked`,
  `requires_approval`, `failed`, or `cancelled`.
- A non-loopback daemon accepts either `Authorization: Bearer <XALLET_ADMIN_TOKEN>`
  or a short-lived bearer returned after a verified Identity passkey ceremony.

## Ownership modes

`GET /v1/status` is the first request a client should make. A fresh daemon
returns `ownership: unowned` and `mode: observe`. In this mode Xallet
automatically maintains the local Computer inventory and Activity without an
Entity or Profile. The read-only `status`, `computers`, `capabilities`,
`composition`, and `activity` views are available. The local Computer's
`refresh` action is also available because it only repeats privacy-safe local
observation; it does not establish authority or enable control. The returned
Operation is durable with no Entity owner and can be followed through its
individual Operation endpoint.

Control, pairing, permissions, routing, synchronization, and remote features
return `409 ownership_required`. `GET /v1/entity` returns
`404 entity_not_established`; `PUT /v1/entity` and `POST /v1/entity/recovery`
remain available. Establishing or recovering an Entity claims the same local
Computer ID and preserves its pre-ownership observation Activity.

## Endpoint catalog

| Surface | Endpoints | Use |
| --- | --- | --- |
| Status | `GET /v1/status` | Read `unowned`/`owned` ownership and `observe`/`control` mode. |
| Entity | `GET`, `PUT /v1/entity` | Read or establish this Entity's Profile, owner Identity, and deterministic recovery seed. |
| Entity security | `GET /v1/entity/security`; `POST /v1/entity/security/actions` | Inspect recovery-seed readiness, export its non-secret recovery kit, and enroll an Identity passkey. |
| Passkey authentication | `POST /v1/entity/security/authentication` | Begin or finish a self-hosted WebAuthn authentication ceremony. |
| Entity recovery | `POST /v1/entity/recovery` | Restore an empty local Xallet from an Xallet recovery phrase; legacy bundle recovery remains available for old Entities. |
| Connections | `GET`, `POST /v1/connections`; `GET`, `PATCH /v1/connections/{id}` | Accounts and paired Computers/devices. |
| Connection actions | `POST /v1/connections/actions` | Start or claim pairing. |
| Pockets | `GET`, `POST /v1/pockets`; `GET`, `PATCH /v1/pockets/{id}` | Declare and maintain a named outcome. Pocket reads include aggregate health and live Loads. |
| Pocket actions | `POST /v1/pockets/{id}/actions` | Start or stop all work in a Pocket. |
| Loads | `GET /v1/loads`; `GET /v1/loads/{id}` | Observe live work and its state. |
| Load actions | `POST /v1/loads/{id}/actions` | `start`, `stop`, `restart`, `scale`, or `failover`. A cross-Computer scale-down stops excess Loads before removing durable membership; remote stops may leave the Operation in `requires_approval`. |
| Permissions | `GET`, `POST /v1/permissions`; `GET`, `PATCH /v1/permissions/{id}` | Read/create/update standing policies and pending requests. PATCH changes policy content; lifecycle state changes use actions. |
| Permission actions | `POST /v1/permissions/{id}/actions` | `approve` or `reject` a pending request; `enable`, `disable`, or `revoke` a standing permission. Disable is reversible. Revoke is terminal. Every action returns a durable Operation. |
| Computers | `GET /v1/computers`; `GET /v1/computers/{id}` | Privacy-safe monitoring. Before ownership, only the local provisional Computer is visible. The detail endpoint returns Packages, active Packs, installation evidence, Packets grouped as Volumes, Networks, and Peripherals, and typed relationships. A Pack has `kind: worker` or `kind: container`; Container Packs are Manager-created execution boundaries, not a separate Computer branch. A selected observer failure is reported as a stable `observationWarnings` entry and degrades Computer health. |
| Computer actions | `POST /v1/computers/{id}/actions` | Refresh the local Computer inventory. |
| Capabilities | `GET /v1/capabilities` | Available Organizers, engines, Packages, and plugins. |
| Activity | `GET /v1/activity` | Safe user-visible timeline. |
| Operations | `GET /v1/operations/{id}` | Durable state for a requested action. If `xalletd` restarts before an accepted/running action reports its outcome, the Operation becomes `blocked` with `reason: runtime_restarted` and `retryable: true`; approval-waiting and terminal Operations remain unchanged. |

### Computer hierarchy

`GET /v1/computers/{id}` is the composed Computer view. There is no separate
`/graph` or `/snapshot` endpoint: clients receive the complete privacy-safe
hierarchy in one request and may use nested routes only for focused reads.

```text
/v1/computers/{computerId}
├── /packages
│   └── /{packageId}
├── /packs
│   └── /{packId}
│       └── /packets
└── /packets
    ├── /volumes
    │   └── /{packetId}
    ├── /networks
    │   └── /{packetId}
    └── /peripherals
        └── /{packetId}
```

Package roles are filters because a Package may have more than one role:
`GET /v1/computers/{id}/packages?role=manager`. Package, Pack, and Packet IDs
must be percent-encoded when placed in a path segment. Worker Packs and
Container Packs share the `/packs` collection; `relations` uses `creates` and
`contains` to show their topology.

Packet collections report observation completeness even when privacy prevents
Xallet from exposing individual identities. For example, Xallet can report an
aggregate external Volume count without disclosing its mount path or
engine-native name. An individually exposed Packet includes
`observedByPackageId`, allowing a client to explain which selected Organizer
reported it without exposing that Organizer's native probe data. Packet IDs
are stable Xallet identities; a refresh removes observations no longer
reported by the active Organizer Packages.

An individual Packet may include one kind-specific summary. Volume summaries
contain only scope, capacity, availability, and writable state. Network
summaries contain online/private state and aggregate interface count.
Peripheral summaries contain only class and count. These fields make headless
monitoring useful without exposing a mount path, address, SSID, device name,
serial number, or provider-native identifier.

## Examples

Start by reading local status and the automatically observed Computer:

```sh
curl http://127.0.0.1:8090/v1/status
curl http://127.0.0.1:8090/v1/computers
```

Ownership is optional for those monitoring reads. When control is needed,
create your Profile. Xallet creates the backing Entity, attaches the first
managing Identity, returns a one-time 24-word recovery phrase for backup, and
claims and refreshes this same Computer:

```sh
curl -X PUT http://127.0.0.1:8090/v1/entity \
  -H 'Content-Type: application/json' \
  -d '{"profile":{"displayName":"Ada"},"identity":{"kind":"person","label":"Ada’s passkey"}}'
```

The response contains `recoverySeed` exactly once. The client must show it for
offline backup and must not persist or log it. The response also contains a
non-secret `recoveryDescriptor`; its `coordinator` certificate proves that the
seed-derived Entity authority authorized this Computer's Main-peer key. The
descriptor can be saved later through the `export-recovery-kit` security
action. To restore, provide `security` with an existing `recoveryPhrase` and
optional `recoveryPassphrase`. Read
[Xallet Seed v1](xallet-seed.md) for the deterministic ownership contract.

Passkeys belong to the managing Identity, not to the Entity. A client starts
`begin-passkey-registration`, gives its returned `publicKey` options to the
platform WebAuthn API, then returns the credential response through
`finish-passkey-registration`. Authentication uses the separate `begin` and
`finish` actions on `/v1/entity/security/authentication`.

List what is active:

```sh
curl http://127.0.0.1:8090/v1/loads
curl http://127.0.0.1:8090/v1/activity
```

Start a Pocket and observe the result:

```sh
curl -X POST http://127.0.0.1:8090/v1/pockets/POCKET_ID/actions \
  -H 'Content-Type: application/json' \
  -d '{"action":"start"}'

curl http://127.0.0.1:8090/v1/operations/OPERATION_ID
```

Pocket health is returned directly on `GET /v1/pockets/{id}`. Its `health`
summary gives one stable status for the Pocket (`unknown`, `starting`,
`healthy`, `degraded`, `failed`, or intentional `stopped`) and counts ready,
degraded, and failed Items; `loads` retains the per-instance observations
needed for deeper diagnosis.

Composed Pocket input may include `composition.rollout` with the supported
`rolling` strategy and an optional `progressDeadlineSeconds` (maximum 86400;
the default is five minutes). Optional absolute `maxSurge` and
`maxUnavailable` limits bound concurrent replacement batches. A batch never
creates more new Loads than `maxSurge`, and a zero-surge batch never retires
more old Loads than `maxUnavailable`; every new batch waits for readiness. A
timed-out or unhealthy replacement becomes a failed operation and the backend
restores the prior healthy revision.

## Interface composition

`xalletd` starts with `xallet-api-v1` enabled. A host embedding the runtime can
replace it with another admitted Interface before it builds its router:

```go
server.SetInterfacePlugins(runtime.NewV1InterfacePlugin())
```

The Kernel always retains `/.well-known/xallet-node`, `/healthz`, and its
authenticated peer-transport boundary. Interface selection changes only
presentation: lifecycle, permissions, approvals, audit, and provider
boundaries remain in the Xallet control plane.
