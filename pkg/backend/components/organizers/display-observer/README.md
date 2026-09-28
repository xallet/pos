# Xallet Display Observer Organizer Package

`xallet.io/display-observer` owns host display readiness observation. It
returns only platform, native-display, X11/Wayland, and recording summaries
through `xallet.display.v1`; it does not return screenshots, window data, or
desktop input state. Its platform-specific readiness mechanics are provided by
the public `github.com/xallet/xallet/sdk/displayprobe` SDK, which is also used by xalletd's
unconfigured development fallback.
