# Host Capability Broker

Status: first enforceable Host boundary implemented.

Xallet separates control-plane policy from operating-system mechanics. `xalletd`
owns Entity trust, Pocket intent, grants, approvals, placement, and audit. The
Host Capability Broker is an Organizer Package that receives an
identity-bound authorization context immediately before a Worker Package may
perform a native action.

```text
Pocket intent
    ↓
xalletd policy and Package admission
    ↓  approved Package / Node / Worker / Load / capability
Host Capability Broker
    ↓  allow or deny
Worker Package
    ↓
native operating-system action
```

The versioned contract is `xallet.host.v1`. A request names the capability and
the selected Package, Node, Worker, optional Container, Pocket Item, and Load.
It contains the kernel-issued authorization context for those same identities.
The broker rejects identity mismatches, an action that policy did not allow,
or a capability outside that authorization scope.

The first capability is `host.process.spawn`. The Process Runner and Script
Runner cannot apply work without that scope and a matching approval context.
If the broker is unavailable or denies the request, the Load becomes blocked
before the Worker Package's native handler runs. Allowed and denied decisions
are written to audit and projected into product-normalized Activity.

For process spawning, bounded command, argument, and working-directory intent
crosses the Host contract because the broker must inspect the exact action.
Environment values, credentials, process IDs, command output, and database
access do not cross it. An allowed decision contains a 30-second permit bound
to the Package, Node, Worker, Pocket Item, Load, and SHA-256 digest of that
intent. The bundled Worker recomputes the digest immediately before execution
and rejects a changed or expired permit.

The platform inspector also verifies that the executable and working directory
exist. macOS and Linux/Unix reject non-executable, set-user-ID, and set-group-ID
files. Windows accepts only explicitly resolved `.exe` or `.com` files, rather
than silently introducing shell-script interpretation.

## Current boundary and next depth

The current implementation provides platform-aware process admission and
exact-intent enforcement in Xallet's bundled Workers. It is not yet an OS
sandbox or privileged system service, so an untrusted third-party executable
must not be treated as contained merely because it has a Host permit. Native
macOS sandbox/Endpoint Security integration, Linux namespaces/Landlock/seccomp,
and Windows restricted tokens/Job Objects remain future platform adapters.
File, network, display, and peripheral capabilities must be added individually
to the versioned Host contract; a generic unrestricted native-action
capability is deliberately not provided.
