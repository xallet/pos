# Script Runner Worker Package

`script-runner` is the local Worker Package for approved, user-authorized
script execution. It receives a provider-neutral `xallet.plugin.v1` request,
runs the requested command in its private process, and returns a bounded action
result plus normalized Worker lifecycle state.

The command supports both one-shot stdin/stdout requests and the persistent
local IPC startup contract used by composed Worker Packages. When
`XALLET_PACKAGE_IPC_ENDPOINT` is present, the launcher serves the same typed
contract over that endpoint and remains available for health, observation, and
multiple Worker actions.

The Package requires an approval ID for execution. Command output, stderr,
absolute paths, and process details are never included in observation or health
responses. The Package depends only on the public plugin protocol and can be
built independently of `xalletd`.

Successful execution and removal emit typed `xallet.worker.event.v1` facts in
the plugin result. Output remains bounded to the approved action response and
is not copied into the durable control-event stream. Declared devcontainer
initialize and shutdown commands use this same Worker boundary when the
Package is selected; xalletd retains only the lifecycle ordering and safe
result.
