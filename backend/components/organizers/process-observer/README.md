# Xallet Process Observer Organizer Package

`xallet.io/process-observer` owns the native host process observation command.
It returns only a process count, status, and observation timestamp through
`xallet.process.v1`; names, PIDs, arguments, parents, paths, and native output
remain inside the Package.

The runtime keeps the normalized `Computer.Processes` projection and controls
whether the development fallback is allowed when this Package is not selected.
The native process-count probe is shared through the public
`backend/sdk/processprobe` SDK.
