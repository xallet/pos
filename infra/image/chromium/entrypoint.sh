#!/bin/sh
set -eu

cdp_port="${CHROMIUM_CDP_PORT:-9222}"
internal_cdp_port="${CHROMIUM_INTERNAL_CDP_PORT:-9223}"
profile_directory="${CHROMIUM_PROFILE_DIR:-/data/chromium}"

case "${cdp_port}:${internal_cdp_port}" in
  *[!0-9:]*|:*|*:)
    echo "CHROMIUM_CDP_PORT and CHROMIUM_INTERNAL_CDP_PORT must be integers" >&2
    exit 1
    ;;
esac
if [ "${cdp_port}" -lt 1 ] || [ "${cdp_port}" -gt 65535 ]; then
  echo "CHROMIUM_CDP_PORT must be between 1 and 65535" >&2
  exit 1
fi
if [ "${internal_cdp_port}" -lt 1 ] || [ "${internal_cdp_port}" -gt 65535 ]; then
  echo "CHROMIUM_INTERNAL_CDP_PORT must be between 1 and 65535" >&2
  exit 1
fi
if [ "${cdp_port}" = "${internal_cdp_port}" ]; then
  echo "public and internal Chromium CDP ports must differ" >&2
  exit 1
fi

mkdir -p "${profile_directory}"

set -- \
  --remote-debugging-address=0.0.0.0 \
  --remote-debugging-port="${internal_cdp_port}" \
  --remote-allow-origins='*' \
  --user-data-dir="${profile_directory}" \
  --no-sandbox \
  --no-first-run \
  --no-default-browser-check \
  --disable-background-networking \
  --disable-breakpad \
  --disable-component-update \
  --disable-dev-shm-usage \
  "$@"

if [ -n "${WAYLAND_DISPLAY:-}" ]; then
  set -- --ozone-platform=wayland --enable-features=UseOzonePlatform "$@"
else
  set -- --ozone-platform=x11 "$@"
fi

cleanup() {
  if [ -n "${relay_pid:-}" ]; then kill "${relay_pid}" 2>/dev/null || true; fi
  if [ -n "${chromium_pid:-}" ]; then kill "${chromium_pid}" 2>/dev/null || true; fi
}
trap cleanup EXIT INT TERM

chromium "$@" &
chromium_pid=$!

attempt=0
until curl --fail --silent "http://127.0.0.1:${internal_cdp_port}/json/version" >/dev/null 2>&1; do
  attempt=$((attempt + 1))
  if [ "${attempt}" -ge 100 ]; then
    echo "Chromium CDP did not become ready on internal port ${internal_cdp_port}" >&2
    exit 1
  fi
  if ! kill -0 "${chromium_pid}" 2>/dev/null; then
    echo "Chromium exited before CDP became ready" >&2
    wait "${chromium_pid}" || true
    exit 1
  fi
  sleep 0.1
done

sed \
  -e "s/@PUBLIC_CDP_PORT@/${cdp_port}/g" \
  -e "s/@INTERNAL_CDP_PORT@/${internal_cdp_port}/g" \
  /usr/local/share/xallet-chromium-target/nginx.conf.template \
  > /tmp/xallet-chromium-nginx.conf

nginx -c /tmp/xallet-chromium-nginx.conf -g 'daemon off;' &
relay_pid=$!

echo "Xallet Chromium target ready: CDP_PORT=${cdp_port}"
wait "${chromium_pid}"
