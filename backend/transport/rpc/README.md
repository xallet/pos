# Authenticated Package RPC

Remote Package calls use mutual TLS over TCP. Both Nodes present certificates
issued by a trusted Xallet CA. Each certificate must contain exactly one
Xallet Node identity URI in the form `xallet://node/<node-id>`.

- The server requires a client certificate and checks its Node ID against
  `AllowedPeerNodeIDs`.
- The client requires a server certificate, validates it against `RootCAs`,
  and checks the expected server Node ID.
- TLS verification cannot be disabled by the client.
- Requests and responses use the same `xallet.package.v1` contract as local
  IPC, including request IDs, deadlines, Package IDs, and target Node IDs.

Certificate issuance, pairing, and trust-store persistence remain Node
management responsibilities. This transport only enforces the resulting
trust decision at the Package boundary.
