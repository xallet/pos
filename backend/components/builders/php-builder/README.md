# PHP Builder Package

`xallet.io/php-builder` is the standalone Builder Package for observing the
PHP interpreter on the local Computer. It reuses the shared version-probe
mechanics while owning the PHP-specific candidate and the scoped
`builder.observe.php` capability.

The Package communicates with `xalletd` through the public plugin protocol over
IPC (or stdio as a direct development fallback).
