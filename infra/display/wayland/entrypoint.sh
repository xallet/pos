#!/bin/sh
set -eu

runtime_directory="${XDG_RUNTIME_DIR:-/run/xallet-wayland}"
wayland_display="${WAYLAND_DISPLAY:-wayland-0}"
surface_width="${SURFACE_WIDTH:-1920}"
surface_height="${SURFACE_HEIGHT:-1080}"
monitor_layout="${MONITOR_LAYOUT:-primary,0,0,1920,1080,1,normal,true}"

if [ "$(id -u)" -eq 0 ]; then
  mkdir -p "${runtime_directory}"
  chown 1000:1000 "${runtime_directory}"
  chmod 0700 "${runtime_directory}"
  exec setpriv --reuid 1000 --regid 1000 --clear-groups \
    /usr/local/bin/xallet-display-wayland
fi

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
  "${runtime_directory}/${wayland_display}.lock" \
  "${runtime_directory}/sway-ipc.sock"

monitor_count="$(printf '%s\n' "${monitor_layout}" | awk 'NF { count++ } END { print count + 0 }')"
if [ "${monitor_count}" -lt 1 ] || [ "${monitor_count}" -gt 32 ]; then
  echo "Wayland monitor count must be between 1 and 32" >&2
  exit 1
fi

config="${runtime_directory}/sway.conf"
{
  echo "xwayland disable"
  echo "default_border none"
  echo "default_floating_border none"
  index=0
  printf '%s\n' "${monitor_layout}" | while IFS=, read -r monitor_name monitor_x monitor_y monitor_width monitor_height monitor_scale monitor_transform monitor_primary; do
    [ -n "${monitor_name}" ] || continue
    index=$((index + 1))
    pixel_width="$(awk -v logical="${monitor_width}" -v scale="${monitor_scale}" 'BEGIN { printf "%.0f", logical * scale }')"
    pixel_height="$(awk -v logical="${monitor_height}" -v scale="${monitor_scale}" 'BEGIN { printf "%.0f", logical * scale }')"
    case "${monitor_transform}" in
      90|270|flipped-90|flipped-270)
        rotated="${pixel_width}"
        pixel_width="${pixel_height}"
        pixel_height="${rotated}"
        ;;
    esac
    echo "output HEADLESS-${index} resolution --custom ${pixel_width}x${pixel_height} position ${monitor_x} ${monitor_y} scale ${monitor_scale} transform ${monitor_transform}"
  done
} >"${config}"

WLR_BACKENDS=headless \
WLR_HEADLESS_OUTPUTS="${monitor_count}" \
WLR_LIBINPUT_NO_DEVICES=1 \
WLR_RENDERER=pixman \
SWAYSOCK="${runtime_directory}/sway-ipc.sock" \
sway --unsupported-gpu --config "${config}" \
  >"${runtime_directory}/sway.log" 2>&1 &
sway_pid=$!

cleanup() {
  kill "${sway_pid}" 2>/dev/null || true
}
trap cleanup EXIT INT TERM

attempt=0
until swaymsg --socket "${runtime_directory}/sway-ipc.sock" --type get_outputs --raw >/dev/null 2>&1; do
  attempt=$((attempt + 1))
  if [ "${attempt}" -ge 100 ]; then
    echo "Sway did not become ready in ${runtime_directory}" >&2
    if [ -f "${runtime_directory}/sway.log" ]; then
      cat "${runtime_directory}/sway.log" >&2
    fi
    exit 1
  fi
  if ! kill -0 "${sway_pid}" 2>/dev/null; then
    echo "Sway exited before its Wayland socket became ready" >&2
    if [ -f "${runtime_directory}/sway.log" ]; then
      cat "${runtime_directory}/sway.log" >&2
    fi
    exit 1
  fi
  sleep 0.1
done

actual_wayland_socket="$(find "${runtime_directory}" -maxdepth 1 -type s -name 'wayland-*' | head -n 1)"
if [ -z "${actual_wayland_socket}" ]; then
  echo "Sway did not create a Wayland display socket" >&2
  exit 1
fi
if [ "${actual_wayland_socket}" != "${runtime_directory}/${wayland_display}" ]; then
  ln -s "${actual_wayland_socket}" "${runtime_directory}/${wayland_display}"
fi

observed_monitors="$(swaymsg --socket "${runtime_directory}/sway-ipc.sock" --type get_outputs --raw | jq '[.[] | select(.active == true)] | length')"
if [ "${observed_monitors}" != "${monitor_count}" ]; then
  echo "Wayland monitor configuration mismatch: requested=${monitor_count} observed=${observed_monitors}" >&2
  swaymsg --socket "${runtime_directory}/sway-ipc.sock" --type get_outputs --raw >&2
  exit 1
fi

observed_layout="$(swaymsg --socket "${runtime_directory}/sway-ipc.sock" --type get_outputs --raw)"
index=0
printf '%s\n' "${monitor_layout}" | while IFS=, read -r monitor_name monitor_x monitor_y monitor_width monitor_height monitor_scale monitor_transform monitor_primary; do
  [ -n "${monitor_name}" ] || continue
  index=$((index + 1))
  if ! printf '%s' "${observed_layout}" | jq -e \
    --arg name "HEADLESS-${index}" \
    --argjson x "${monitor_x}" --argjson y "${monitor_y}" \
    --argjson width "${monitor_width}" --argjson height "${monitor_height}" \
    --argjson scale "${monitor_scale}" --arg transform "${monitor_transform}" \
    '.[] | select(.name == $name and .active == true and .rect.x == $x and .rect.y == $y and .rect.width == $width and .rect.height == $height and .scale == $scale and .transform == $transform)' \
    >/dev/null; then
    echo "Wayland output ${monitor_name} did not match its requested effective layout" >&2
    printf '%s\n' "${observed_layout}" >&2
    exit 1
  fi
done

if ! WAYLAND_DISPLAY="${wayland_display}" wayland-info >/dev/null 2>&1; then
  echo "Wayland output discovery failed on ${runtime_directory}/${wayland_display}" >&2
  exit 1
fi

echo "Xallet Wayland surface ready: XDG_RUNTIME_DIR=${runtime_directory} WAYLAND_DISPLAY=${wayland_display}"

wait "${sway_pid}"
