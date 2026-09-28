# Host Capability Broker

Status: typed native-action boundary implemented for process, filesystem,
network, display, and peripheral capability families; platform process
containment selection and Package consumption are implemented.

Xallet separates control-plane policy from operating-system mechanics. `xalletd`
owns Entity trust, Pocket intent, grants, approvals, placement, and audit. The
Host Capability Broker is an Organizer Package that receives an
identity-bound authorization context immediately before a Package may perform
a native action.

```text
Pocket intent
    ↓
xalletd policy and Package admission
    ↓  approved Package / Computer / applicable runtime identities / capability
Host Capability Broker
    ↓  allow or deny
Consuming Package
    ↓
native operating-system action
```

The versioned contract is `xallet.host.v1`. Every request names a Package and
Computer Node. Worker, Container, Pocket, Item, and Load identities are also
bound when they apply; Organizer-only Computer actions do not invent Worker
identity. The broker rejects identity mismatches, denied actions, capabilities
outside the authorization scope, multiple native intents, and intents that do
not match their capability.

| Capability | Typed intent | Current consumer |
| --- | --- | --- |
| `host.process.spawn` | command, arguments, working directory | Process Runner, Script Runner, environment activation |
| `host.filesystem.read` | operation and absolute native path | available to filesystem observers |
| `host.filesystem.write` | create/write/remove and absolute native path | Filesystem Organizer; Display recording output |
| `host.network.connect` | protocol, destination host, and port | Network Observer HTTP probes |
| `host.network.listen` | protocol, bind host, and port | available to network Organizers |
| `host.display.capture` | surface identity | Display Organizer capture |
| `host.display.input` | surface identity and input class | Display Organizer input |
| `host.display.record` | surface identity and format | Display Organizer recording lifecycle |
| `host.display.permission` | OS permission class | Display Organizer permission onboarding |
| `host.peripheral.observe` | privacy-safe peripheral class | available to peripheral observers |
| `host.peripheral.access` | privacy-safe peripheral class | available to peripheral Organizers |

If the broker is unavailable or denies a request, the action is blocked before
the native handler runs. Allowed and denied decisions are written to audit and
projected into product-normalized Activity when the Computer belongs to an
Entity.

An allowed decision contains a 30-second permit bound to the execution
identities and SHA-256 digest of exactly one typed native intent. The consuming
Package recomputes that digest immediately before execution and rejects a
changed, unrelated, missing, denied, or expired permit.

Process permits also carry a private processEnforcement descriptor selected
by the broker. The shared `github.com/xallet/xallet/sdk/hostexec` SDK applies it before the
native command runs:

- macOS has an opt-in broker-generated, path-bound sandbox-exec profile. Because
  sandbox-exec is deprecated and can behave differently across launch
  contexts, it is disabled by default; an operator must set
  `XALLET_ENABLE_DARWIN_SANDBOX_EXEC=true` after validating the installed
  runtime. Without that explicit opt-in, the permit remains admission-only;
- Linux probes the exact bubblewrap invocation before selecting it, then uses
  a read-only root, a writable isolated `/tmp`, a bound working directory, and
  an isolated network namespace when it is installed and usable; and
- Windows uses a Job Object with kill-on-close semantics.

The broker probes platform support rather than checking only whether a binary
exists. If the host cannot create the selected boundary, it returns an
explicit admission-only descriptor. Packages must not describe that mode as
contained. The host-broker Package accepts XALLET_HOST_ENFORCEMENT=strict for
a fail-closed production deployment. In that mode it blocks a native Worker
when the platform primitive is unavailable; the default development mode
continues to report the fallback explicitly.

Sensitive action content stays narrower than the permit. Display input binds
the surface and input class but does not carry typed text or key data. Network
intent carries destination host and port but no URL path, query, header,
credential, or payload. Peripheral intent carries a class, never a serial or
provider identifier. Filesystem paths cross only the private Package boundary
and never enter the public Computer graph.

The local inspector verifies executable and working-directory availability and
places their canonical paths in the permit consumed by the Worker.
macOS and Linux/Unix reject non-executable, set-user-ID, and set-group-ID files.
Windows accepts only explicitly resolved `.exe` or `.com` files. It also
rejects filesystem-root mutation, unavailable filesystem targets, wildcard
outbound destinations, unscoped multicast, privileged listener ports, and
broad `all`/`raw` peripheral access.

Network health probes remain bound to the originally admitted destination after
the permit check: the native HTTP client rejects redirects that change scheme,
hostname, or port. This prevents an approved probe URL from being used as a
redirector to reach another authority.

The host-local filesystem volume Package repeats the canonical-path check at
the mutation boundary. It rejects symbolic-link components and refuses to
remove anything that is not a real directory, so a stale or redirected volume
request cannot broaden into an arbitrary file operation.

## Current boundary and next depth

The current implementation provides platform-aware admission, exact-intent
enforcement, and a real process containment path where the platform primitive
is available. It is not yet a complete OS policy service: filesystem, network,
display, and peripheral permits still rely on the consuming Organizer obeying
the typed permit, and the process fallback is intentionally admission-only.
Native macOS Endpoint Security, Linux Landlock/seccomp/cgroup policy, and
Windows restricted-token plus filesystem/network policy remain the next
enforcement depth. A generic unrestricted native-action capability is
deliberately not provided.
