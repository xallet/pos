# Package transport boundary

Package callers depend on `transport.PackageClient`, which has one operation:
send a versioned `github.com/xallet/xallet/protocol` request and receive its response. The
client contract is intentionally independent of where the Package runs.

- `transport/memory` is a synchronous test transport.
- `transport/ipc` is the local desktop transport, using Unix sockets or
  Windows named pipes.
- `transport/rpc` is the authenticated Node-to-Node transport using mTLS and
  Xallet Node identity certificates.

The same Package request and response validation is applied across each
transport. Package projects should depend on the protocol and client
contract, not on a concrete transport implementation or the kernel's private
directories.
