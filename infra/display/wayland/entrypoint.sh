#!/bin/sh
set -eu

runtime_directory="${XDG_RUNTIME_DIR:-/run/xallet-wayland}"
wayland_display="${WAYLAND_DISPLAY:-wayland-0}"
surface_width="${SURFACE_WIDTH:-1920}"
surface_height="${SURFACE_HEIGHT:-1080}"

case "${surface_width}:${surface_height}" in
  *[!0-9:]*|:*|*:)
    echo "surface width and height must be positive integers" >&2
    exit 1
    ;;
esac
if [ "${surface_width}" -lt 1 ] || [ "${surface_height}" -lt 1 ]; then
  echo "surface width and height must be positive integers" >&2
  exit 1
fi

mkdir -p "${runtime_directory}"
chmod 0700 "${runtime_directory}"
rm -f "${runtime_directory}/${wayland_display}" \
  "${runtime_directory}/${wayland_display}.lock"

weston \
  --backend=headless-backend.so \
  --socket="${wayland_display}" \
  --width="${surface_width}" \
  --height="${surface_height}" \
  --idle-time=0 \
  --log="${runtime_directory}/weston.log" &
weston_pid=$!

cleanup() {
  kill "${weston_pid}" 2>/dev/null || true
}
trap cleanup EXIT INT TERM

attempt=0
until wayland-info >/dev/null 2>&1; do
  attempt=$((attempt + 1))
  if [ "${attempt}" -ge 100 ]; then
    echo "Weston did not become ready on ${runtime_directory}/${wayland_display}" >&2
    if [ -f "${runtime_directory}/weston.log" ]; then
      cat "${runtime_directory}/weston.log" >&2
    fi
    exit 1
  fi
  if ! kill -0 "${weston_pid}" 2>/dev/null; then
    echo "Weston exited before its Wayland socket became ready" >&2
    if [ -f "${runtime_directory}/weston.log" ]; then
      cat "${runtime_directory}/weston.log" >&2
    fi
    exit 1
  fi
  sleep 0.1
done

echo "Xallet Wayland surface ready: XDG_RUNTIME_DIR=${runtime_directory} WAYLAND_DISPLAY=${wayland_display}"

wait "${weston_pid}"
