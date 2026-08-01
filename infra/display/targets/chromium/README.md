# Chromium display target

This image is a reference/test target for Xallet-managed display sessions. It
contains Chromium and exposes its caller-owned CDP endpoint, but contains no
interaction provider, display server, viewer gateway, or AI agent.

Xallet injects either `DISPLAY` or the Wayland runtime environment. The
entrypoint selects the matching Chromium Ozone backend. A private reverse proxy
exposes Chromium's loopback CDP listener on port 9222 to the application
network, normalizes Chromium's Host-header restriction, and rewrites the
returned WebSocket address to the target service alias. The workload declares
no host publication.

The registry workload is `xallet.chromium-target.oci`. Its image is built by
Xallet's normal OCI application planner from the local source tree; it is not a
published production browser image.
