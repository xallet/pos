# Xallet private audio runtime

This image runs a session-scoped PulseAudio service with a null output, its
system-output monitor source, and a null microphone source. It listens only on
a Unix socket in `/run/xallet-audio`; it exposes no TCP port.

Xallet owns the socket volume and mounts it only into workloads authorized for
the session. The target receives it after separate playback, microphone, and
system-capture grants are validated. Interaction providers do not receive raw
audio access. WebRTC and capture workloads must pass their own grant checks
before D4/D5 attach this same private runtime.
