#!/bin/sh
set -eu

runtime_directory="${XALLET_AUDIO_RUNTIME_DIR:-/run/xallet-audio}"
pulse_socket="${runtime_directory}/pulse/native"
sample_format="${AUDIO_SAMPLE_FORMAT:-s16le}"
sample_rate="${AUDIO_SAMPLE_RATE:-48000}"
channels="${AUDIO_CHANNELS:-2}"
output_device="${AUDIO_OUTPUT_DEVICE:-xallet_output}"
input_device="${AUDIO_INPUT_DEVICE:-xallet_microphone}"
output_level="${AUDIO_OUTPUT_LEVEL:-100}"
input_level="${AUDIO_INPUT_LEVEL:-100}"
output_muted="${AUDIO_OUTPUT_MUTED:-false}"
input_muted="${AUDIO_INPUT_MUTED:-false}"

case "${sample_rate}:${channels}:${output_level}:${input_level}" in
  *[!0-9:]*|:*|*:)
    echo "audio rate, channels, and levels must be integers" >&2
    exit 1
    ;;
esac
if [ "${sample_rate}" -lt 8000 ] || [ "${sample_rate}" -gt 192000 ] || \
  [ "${channels}" -lt 1 ] || [ "${channels}" -gt 8 ] || \
  [ "${output_level}" -lt 0 ] || [ "${output_level}" -gt 100 ] || \
  [ "${input_level}" -lt 0 ] || [ "${input_level}" -gt 100 ]; then
  echo "audio format or level is outside its supported range" >&2
  exit 1
fi
case "${sample_format}" in
  s16le|s24le|float32le) ;;
  *) echo "unsupported audio sample format ${sample_format}" >&2; exit 1 ;;
esac
case "${output_muted}:${input_muted}" in
  true:true|true:false|false:true|false:false) ;;
  *) echo "audio mute values must be true or false" >&2; exit 1 ;;
esac

mkdir -p "${runtime_directory}/pulse"
chown -R pulse:pulse "${runtime_directory}"
chmod 0750 "${runtime_directory}" "${runtime_directory}/pulse"
rm -f "${pulse_socket}"
rm -f "${runtime_directory}/.ready"

pulseaudio \
  --system \
  --daemonize=no \
  --disallow-exit \
  --exit-idle-time=-1 \
  --log-target=stderr \
  --load="module-native-protocol-unix socket=${pulse_socket} auth-anonymous=1" \
  --load="module-null-sink sink_name=xallet_output format=${sample_format} rate=${sample_rate} channels=${channels}" \
  --load="module-null-source source_name=xallet_microphone format=${sample_format} rate=${sample_rate} channels=${channels}" &
pulse_pid=$!

cleanup() {
  kill "${pulse_pid}" 2>/dev/null || true
}
trap cleanup EXIT INT TERM

attempt=0
until PULSE_SERVER="unix:${pulse_socket}" pactl info >/dev/null 2>&1; do
  attempt=$((attempt + 1))
  if [ "${attempt}" -ge 100 ]; then
    echo "PulseAudio did not become ready on ${pulse_socket}" >&2
    exit 1
  fi
  if ! kill -0 "${pulse_pid}" 2>/dev/null; then
    echo "PulseAudio exited before its private socket became ready" >&2
    wait "${pulse_pid}" || true
    exit 1
  fi
  sleep 0.1
done

PULSE_SERVER="unix:${pulse_socket}" pactl set-default-sink "${output_device}"
PULSE_SERVER="unix:${pulse_socket}" pactl set-default-source "${input_device}"
PULSE_SERVER="unix:${pulse_socket}" pactl set-sink-volume "${output_device}" "${output_level}%"
PULSE_SERVER="unix:${pulse_socket}" pactl set-source-volume "${input_device}" "${input_level}%"
PULSE_SERVER="unix:${pulse_socket}" pactl set-sink-mute "${output_device}" "${output_muted}"
PULSE_SERVER="unix:${pulse_socket}" pactl set-source-mute "${input_device}" "${input_muted}"

chmod 0666 "${pulse_socket}"
touch "${runtime_directory}/.ready"
echo "Xallet private audio runtime ready: PULSE_SERVER=unix:${pulse_socket}"
wait "${pulse_pid}"
