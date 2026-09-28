# X Post Worker

This Worker owns the X post workflow: wait for a page, fill the composer, and
optionally submit it. It receives a provider-neutral
`xallet.webview.v1` Controller; it does not own CDP transport, browser
credentials, session identity, or provider-native page clients.

The development `pkg/backend/cmd/xpost` command only parses flags, attaches the
Webview Organizer, invokes this Worker, and copies an explicitly requested
screenshot artifact.
