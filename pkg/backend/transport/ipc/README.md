# Local Package IPC

The IPC server and client use the same versioned JSON request/response
contract on every supported desktop OS.

- Unix-like systems use a filesystem Unix-domain socket. The endpoint is
  created with mode `0600` and removed when the server closes.
- Windows uses a named pipe such as
  `\\.\pipe\xallet-package-<package-id>`. Its DACL grants access only to the
  creating user and the Windows system account.

Package code should use `ipc.NewServer` and `ipc.Call`; it should not select a
platform transport directly. Remote Nodes will use the separate authenticated
RPC transport when that boundary is introduced.

Long-running plugin Packages should use `ipc.NewPluginServer` and
`ipc.DialPlugin`. The plugin client keeps one connection open and carries
multiple versioned requests, while the transport still applies request
deadlines, bounds each newline-delimited frame independently, and validates
response protocol and request identity. The public plugin contract is exposed
from `github.com/xallet/xallet/protocol/plugin`, so Package projects do not import the
runtime's private implementation packages.
