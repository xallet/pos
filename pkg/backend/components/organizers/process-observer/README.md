# Xallet Process Observer Organizer Package

`xallet.io/process-observer` owns the native host process observation command.
It returns only a process count, status, and observation timestamp through
`xallet.process.v1`. macOS and Linux count PID-only `ps` output; on Windows,
PowerShell performs the count inside `Get-Process` before returning a scalar.
Names, PIDs, arguments, parents, paths, owners, and native output remain inside
the Package.

The runtime keeps the normalized `Computer.Processes` projection and controls
whether the development fallback is allowed when this Package is not selected.
The native process-count probe is shared through the public
`github.com/xallet/xallet/sdk/processprobe` SDK.
