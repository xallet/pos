# Xallet headless Wayland surface

This image runs Sway with wlroots' headless backend. It is a Linux display
surface only: it does not contain a browser, game engine, AI agent, remote
viewer, or public transport.

The Wayland socket is written below `XDG_RUNTIME_DIR`. Xallet mounts an
application-lifecycle named volume there and attaches it only to the target.
The interaction provider receives typed target endpoints or handles, never the
raw compositor socket. Wayland is intentionally not exposed as a TCP endpoint.

The image supports up to 32 logical outputs with position, scale, and
transform. GPU delegation, private audio, capture, and authenticated streaming
remain separate runtime capabilities and are not implied by this image.
