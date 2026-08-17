#!/bin/sh
set -eu

display_number="${DISPLAY_NUMBER:-99}"
display=":${display_number}"
geometry="${GEOMETRY:-1920x1080x24}"
monitor_layout="${MONITOR_LAYOUT:-primary,0,0,1920,1080,1,normal,true}"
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

printf '%s\n' "${monitor_layout}" | while IFS=, read -r monitor_name monitor_x monitor_y monitor_width monitor_height monitor_scale monitor_transform monitor_primary; do
  [ -n "${monitor_name}" ] || continue
  monitor_mm_width="$(awk -v pixels="${monitor_width}" -v scale="${monitor_scale}" 'BEGIN { value = pixels * 25.4 / (96 * scale); if (value < 1) value = 1; printf "%d", value }')"
  monitor_mm_height="$(awk -v pixels="${monitor_height}" -v scale="${monitor_scale}" 'BEGIN { value = pixels * 25.4 / (96 * scale); if (value < 1) value = 1; printf "%d", value }')"
  monitor_output="none"
  if [ "${monitor_primary}" = "true" ]; then
    monitor_output="screen"
  fi
  xrandr --display "${display}" --setmonitor "${monitor_name}" \
    "${monitor_width}/${monitor_mm_width}x${monitor_height}/${monitor_mm_height}+${monitor_x}+${monitor_y}" "${monitor_output}"
done

configured_monitors="$(printf '%s\n' "${monitor_layout}" | awk 'NF { count++ } END { print count + 0 }')"
observed_monitors="$(xrandr --display "${display}" --listmonitors | sed -n '1s/Monitors: //p')"
if [ "${observed_monitors}" != "${configured_monitors}" ]; then
  echo "X11 monitor configuration mismatch: requested=${configured_monitors} observed=${observed_monitors}" >&2
  xrandr --display "${display}" --listmonitors >&2
  exit 1
fi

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
