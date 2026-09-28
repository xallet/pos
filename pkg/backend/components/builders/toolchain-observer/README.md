# Toolchain Observer Builder Package

`xallet.io/toolchain-observer` is a standalone, generic Builder Package. It
observes explicitly configured language runtimes, interpreters, and compilers
available on the local Computer, then returns normalized Package facts through
`xallet.plugin.v1`.

Family-specific defaults belong to scoped Builder Packages such as
`xallet.io/python-builder` and `xallet.io/go-builder`. The generic observer
does not bundle those families; a caller supplies candidates through Package
configuration or typed intent.

The typed `xallet.builder.v1` intent may add registry-declared service
candidates. The Package performs their command lookup and version probe while
xalletd receives only the normalized Builder Package observation.

The Package deliberately does not return executable paths or raw version
command output. `xalletd` maps the normalized observation into the Computer
Package graph. If this Package is not installed, the development runtime keeps
its bounded in-process probe as a fallback; that fallback may use the SDK's
common candidate set and is not a selected Package composition.
The native lookup and version probing are shared through the public
`github.com/xallet/xallet/sdk/toolchainprobe` boundary, so the fallback and the standalone
Builder Package use the same observation behavior.

The executable entrypoint is
`pkg/backend/cmd/xallet-package-toolchain-observer` and its registry manifest is
`infra/registry/plugins/toolchain-observer.xallet.yaml`.
