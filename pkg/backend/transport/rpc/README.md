# Authenticated RPC

`github.com/xallet/xallet/transport/rpc` provides the remote process boundary for Xallet. It
uses mutual TLS over TCP; it is not a public HTTP interface and it is not a
Package role.

## Package RPC

Package-to-Package calls use the `xallet.package.v1` request and response
contract. A host must supply a TLS certificate plus one explicit peer-trust
decision:

- a client CA pool and an allow-list of Node IDs, or
- a dynamic peer verifier that validates the presented certificate against
  durable Node trust state.

The server requires a client certificate. The client requires a server
certificate, validates it through its supplied trust pool, and verifies the
expected Xallet Node ID from the certificate identity URI. TLS verification
cannot be disabled. Handlers can retrieve that authenticated Node ID from the
request context and must bind any source identity in the payload to it.

## Trusted Node-control RPC

Node authority is a kernel concern, so trusted Node-control traffic uses the
separate `xallet.node-control.v1` envelope rather than the Package contract.
It currently carries these operations:

- `load.command`, `load.logs`, and `load.exec`;
- `replication.pull` and `replication.push`;
- `guest-enrollment.claim` and `guest-enrollment.inventory`;
- `volume-snapshot-handoff.attest`; and
- `worker-handoff.prepare`, `worker-handoff.activate`, and
  `worker-handoff.cancel`.

Each runtime creates one public RPC certificate from its protected local
Ed25519 Node key. Pairing persists that certificate on the paired Node record;
the private key remains only in the platform key store. A Node-control server
checks the exact paired certificate pin and current paired/trusted Node state
on every TLS handshake. A caller likewise pins the target's certificate and
expected Node ID. A certificate rotation therefore needs an explicit trusted
Node-record update before it can connect.

An advertised Node-control endpoint has capability
`runtime.node.control.rpc` and the strict shape
`xallet-rpc://host:port`. It has no HTTP path, credentials, query, or fragment.
The operation is selected by the versioned envelope, not by a URL route.

Guest enrollment is the sole bootstrap exception to normal peer pinning. While
an unconsumed one-time guest-enrollment token exists, a valid self-owned
Xallet certificate may complete TLS solely to invoke
`guest-enrollment.claim`. The handler binds the claimed certificate to that
exact TLS peer before it consumes the token. It rejects inventory and every
other operation until the newly admitted Node is durably paired and pinned.

Mutual TLS proves the communicating Node. Load and Worker-handoff payloads
retain their signed approvals, grants, and replay protections; replication
pulls and batches retain their signed source proof; a volume-snapshot handoff
attestation retains the target Computer's signed import or restore statement.
Those signatures remain the durable authorization proof. When a target
advertises a Node-control endpoint, callers fail closed on a bad or rejected
RPC connection; they do not switch transport under an authenticated command.
The temporary signed HTTP path remains only for a Node that has not advertised
Node-control RPC during development.
