# Xallet Drive Mounter Organizer Package

`xallet.io/drive-mounter` owns drive-backed disk mount mechanics. It receives
the provider name, drive root, mount point, and named secret reference through
`xallet.drive.v1`; the credential value remains outside the protocol. The
Package owns the `rclone` mount process and the unmount command.

The kernel retains drive and disk identity, authorization, desired state,
mount records, and public audit events. A persistent local IPC process is the
intended runtime boundary; the command entrypoint only selects the handler and
transport.
