# Xallet Webview Organizer Package

`xallet.io/webview-organizer` owns browser-backed webview sessions. It keeps
CDP connections, page-scene bridges, DOM actions, screenshots, and webview
events inside a persistent Organizer Package process.

The Package boundary uses `xallet.plugin.v1` over local IPC and carries typed
`xallet.webview.v1` intents. xalletd retains session identity, authorization,
approval, routing, and public state; browser endpoints, page content, native
websocket connections, and artifact mechanics remain inside this Package.

The Package also exposes a small `AttachController` facade for the
unconfigured development fallback. Runtime code does not import the private
CDP or page-scene implementation packages; composed operation still uses the
IPC handler.
