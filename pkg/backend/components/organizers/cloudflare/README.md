# Cloudflare Organizer Package

This Package owns the Cloudflare deployment and removal command mapping. The
executable under `pkg/backend/cmd` only starts the versioned Package transport;
provider mechanics and secret declarations stay scoped here.
