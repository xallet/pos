#!/bin/sh
set -eu

display_number="${DISPLAY_NUMBER:-99}"
display=":${display_number}"
geometry="${GEOMETRY:-1920x1080x24}"
vnc_port="${VNC_PORT:-$((5900 + display_number))}"

cleanup() {
  if [ -n "${vnc_pid:-}" ]; then kill "${vnc_pid}" 2>/dev/null || true; fi
  if [ -n "${xvfb_pid:-}" ]; then kill "${xvfb_pid}" 2>/dev/null || true; fi
}
trap cleanup EXIT INT TERM

Xvfb "${display}" \
  -screen 0 "${geometry}" \
  -ac \
  -listen tcp \
  +extension GLX \
  +render \
  -noreset &
xvfb_pid=$!

attempt=0
until xdpyinfo -display "${display}" >/dev/null 2>&1; do
  attempt=$((attempt + 1))
  if [ "${attempt}" -ge 50 ]; then
    echo "Xvfb did not become ready on ${display}" >&2
    exit 1
  fi
  sleep 0.1
done

x11vnc \
  -display "${display}" \
  -rfbport "${vnc_port}" \
  -forever \
  -shared \
  -nopw \
  -listen 0.0.0.0 &
vnc_pid=$!

echo "Xallet X11 surface ready: DISPLAY=${display} VNC_PORT=${vnc_port}"

wait "${xvfb_pid}"
