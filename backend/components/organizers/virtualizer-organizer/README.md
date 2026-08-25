# Virtualizer Organizer Package

`xallet.io/virtualizer-organizer` owns the native command mechanics for
declared virtualizer lifecycle actions. The kernel sends typed intent through
`xallet.virtualizer.v1`; the kernel retains desired state, authorization,
audit, and Load identity.

The same Package owns local virtualizer disk mechanics: qemu-img creation,
inspection, resizing, and snapshot operations. Disk paths and sizes cross the
boundary as typed intent; native command output is kept inside the Package.

The Package also handles one-shot external virtualizers such as UTM and
explicit deploy-command hypervisors. A completed one-shot action is reported
as completed rather than as a supervised running process.

Local QEMU and Apple Virtualization.framework guests use the persistent
`machine.start`, `machine.stop`, and `machine.status` operations. The Package
owns the native process or framework handle and translates provider state into
the typed machine response; the kernel never constructs the native start or
stop command for a selected Package. The kernel persists the Package and
machine identities and re-enters `machine.status` through this boundary after
restart; it does not recover Package-owned guests from a host PID.

Command output and environment values remain inside the Package process. The
Package returns only an accepted/not-accepted lifecycle result.
