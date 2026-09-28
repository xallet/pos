# Shell Probe Driver

The Shell Probe Driver is the reusable implementation selected by the
`xallet.io/shell-organizer` Package. The product Package remains the
Organizer identity in the Computer graph; this driver owns bounded native
command execution behind `xallet.shell.v1`.

Its declarative `maxArgs` setting limits health-check arguments at the Package
boundary. The driver validates its typed startup config, while xalletd only
validates the config envelope and passes the selected Package identity.
