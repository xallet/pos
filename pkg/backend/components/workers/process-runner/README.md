# Xallet Process Runner Worker Package

`xallet.io/process-runner` owns native long-running process Workers. It
receives the approved Worker lifecycle request over `xallet.plugin.v1`, keeps
the operating-system process handle inside the Package, and returns only the
typed process lifecycle identity and status from `xallet.process.v1`.

`xalletd` retains desired state, authorization, restart policy, quarantine, and
the public Worker projection. Command output and native process handles do
not cross the Package boundary. The Package uses persistent local IPC because
the process handle must remain alive between `apply`, `observe`, and `remove`.

The Package also emits typed `xallet.worker.event.v1` lifecycle facts in the
plugin result. xalletd assigns Entity and Node context and persists those facts
as control events; the Package never writes the kernel event store directly.
