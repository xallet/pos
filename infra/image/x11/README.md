# X11 Display Surface

This image is an Xallet-managed display environment, not a Jangolova runtime.
It provides Xvfb over private X11 TCP plus a VNC endpoint. Xallet starts it
through the existing managed OCI control plane using Docker, Podman, or Apple
Container.

Jangolova remains responsible only for browser or native engine lifecycle.
Xallet passes the surface's `DISPLAY` value with an engine launch request.

VNC is passwordless inside the container and remains application-network only
in managed display sessions. Xallet exposes remote viewing through its
authenticated, loopback-bound VNC-WebSocket gateway.
