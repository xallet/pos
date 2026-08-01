# Xallet headless Wayland surface

This image runs Weston with its headless backend. It is a Linux display
surface only: it does not contain a browser, game engine, AI agent, remote
viewer, or public transport.

The Wayland socket is written below `XDG_RUNTIME_DIR`. Xallet mounts an
application-lifecycle named volume there and gives the same volume handle,
runtime directory, and socket name to an authorized display-engine provider.
Wayland is intentionally not exposed as a TCP endpoint.

The first implementation supports one software-rendered output. GPU
delegation, multiple outputs, PipeWire audio, capture, and authenticated
streaming are separate runtime capabilities and are not implied by this image.
