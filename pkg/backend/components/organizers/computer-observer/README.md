# Xallet Computer Observer Organizer Package

`xallet.io/computer-observer` observes placement-safe facts about the host
Computer: CPU capacity, allocatable memory, network shape, platform, and
containerization. It returns those facts through `xallet.computer.v1` over the
normal Package boundary. Host files, interface names, addresses, and native
command output remain inside the Organizer. The shared host mechanics live in
the public `github.com/xallet/xallet/sdk/computerprobe` SDK, which is also used by xalletd's
unconfigured development fallback.
