# Toolchain Observer Builder Package

`xallet.io/toolchain-observer` is a standalone Builder Package. It observes
language runtimes, interpreters, and compilers available on the local
Computer, then returns normalized Package facts through `xallet.plugin.v1`.

The typed `xallet.builder.v1` intent may add registry-declared service
candidates. The Package performs their command lookup and version probe while
xalletd receives only the normalized Builder Package observation.

The Package deliberately does not return executable paths or raw version
command output. `xalletd` maps the normalized observation into the Computer
Package graph. If this Package is not installed, the development runtime keeps
its bounded in-process probe as a fallback.
The native lookup and version probing are shared through the public
`backend/sdk/toolchainprobe` boundary, so the fallback and the standalone
Builder Package use the same observation behavior.

The executable entrypoint is
`backend/cmd/xallet-package-toolchain-observer` and its registry manifest is
`infra/registry/plugins/toolchain-observer.xallet.yaml`.
