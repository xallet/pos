# Xallet API v1

`xallet-api-v1` is Xallet's built-in interface plugin. It is enabled with
`xalletd` by default and presents one product-level HTTP API to desktop,
mobile, CLI, browser-link, agent, and trusted remote clients. It is independent
of the `xallet-api-legacy` compatibility plugin: a host may expose either or
both without changing the control plane.

The daemon owns the HTTP listener, TLS, CORS, bearer-token checks, and audit
boundary. The plugin only presents product resources through a narrow internal
facade; it cannot access an engine socket, the control-plane database, a
provider credential, or an unredacted host observation.

## Computers and peers

At the runtime boundary, a Computer-level Node can have an `xalletd` Main peer
(Host Node) or Sync peer (Guest Node). Desktop, browser, and mobile clients are
Link peers attached through a Node. `/v1` deliberately presents these as
Computers, Connections, Capabilities, and Activity—not as provider mechanics.
The low-level Node/Peer registration protocol remains documented in the
[standalone `/api` reference](http-api.md).

The machine-readable contract is available from every daemon at:

```text
GET /v1/openapi.json
```

## Conventions

- The default local URL is `http://127.0.0.1:8090`.
- A resource response is `{ "data": { … } }`; a collection is
  `{ "data": [ … ], "nextCursor": "…" }`.
- Errors are `{ "error": { "code", "message", "details" } }`.
- Actions return `202 Accepted` and a durable Operation. Read
  `GET /v1/operations/{id}` until it reaches `completed`, `blocked`,
  `requires_approval`, `failed`, or `cancelled`.
- A non-loopback daemon accepts either `Authorization: Bearer <XALLET_ADMIN_TOKEN>`
  or a short-lived bearer returned after a verified Identity passkey ceremony.

## Resources

| Resource | Endpoints | Use |
| --- | --- | --- |
| Entity | `GET`, `PUT /v1/entity` | Read or establish this Entity's Profile, owner Identity, and passphrase-protected recovery file. |
| Entity security | `GET /v1/entity/security`; `POST /v1/entity/security/actions` | Inspect Entity recovery readiness, export the recovery file, and enroll an Identity passkey. |
| Passkey authentication | `POST /v1/entity/security/authentication` | Begin or finish a self-hosted WebAuthn authentication ceremony. |
| Entity recovery | `POST /v1/entity/recovery` | Restore an empty local Xallet from the downloaded Entity recovery file and passphrase. |
| Connections | `GET`, `POST /v1/connections`; `GET`, `PATCH /v1/connections/{id}` | Accounts and paired Computers/devices. |
| Connection actions | `POST /v1/connections/actions` | Start or claim pairing. |
| Pockets | `GET`, `POST /v1/pockets`; `GET`, `PATCH /v1/pockets/{id}` | Declare and maintain a named outcome. |
| Pocket actions | `POST /v1/pockets/{id}/actions` | Start or stop all work in a Pocket. |
| Loads | `GET /v1/loads`; `GET /v1/loads/{id}` | Observe live work and its state. |
| Load actions | `POST /v1/loads/{id}/actions` | `start`, `stop`, `restart`, `scale`, or `failover`. |
| Permissions | `GET`, `POST /v1/permissions`; `GET`, `PATCH /v1/permissions/{id}` | Read/create/update standing policies and pending requests. |
| Permission actions | `POST /v1/permissions/{id}/actions` | `approve` or `reject` a pending request. |
| Computers | `GET /v1/computers`; `GET /v1/computers/{id}` | Privacy-safe monitoring of trusted Computers. |
| Computer actions | `POST /v1/computers/{id}/actions` | Refresh the local Computer inventory. |
| Capabilities | `GET /v1/capabilities` | Available Layers, virtualizers, and plugins. |
| Activity | `GET /v1/activity` | Safe user-visible timeline. |
| Operations | `GET /v1/operations/{id}` | Durable state for a requested action. |

## Examples

Create your Profile. Xallet creates the backing Entity, attaches the first
managing Identity, returns a passphrase-encrypted recovery file for download,
and immediately checks this Computer:

```sh
curl -X PUT http://127.0.0.1:8090/v1/entity \
  -H 'Content-Type: application/json' \
  -d '{"profile":{"displayName":"Ada"},"identity":{"kind":"person","label":"Ada’s passkey"},"security":{"passphrase":"replace-with-a-long-unique-passphrase"}}'
```

The response contains an opaque `recoveryBundle`. Save it as the supplied file
name. Xallet never stores the passphrase, and the bundle is encrypted with it.
The user can later create another download through `export-recovery-file`, or
restore an otherwise empty local Xallet through `POST /v1/entity/recovery`.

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

The existing [`/api` reference](http-api.md) remains an implementation and
compatibility reference while clients migrate to `/v1`.

## Interface composition

`xalletd` starts with both built-in interfaces enabled. A host embedding the
runtime can select a different public surface before it builds its router:

```go
server.SetInterfacePlugins(runtime.NewV1InterfacePlugin())
```

That leaves `/.well-known/xallet-node`, `/healthz`, and `/v1` available while
the legacy `/api` and `/ingress` compatibility routes are not mounted. This
changes only presentation: lifecycle, permissions, approvals, audit, and
provider boundaries remain in the Xallet control plane.
