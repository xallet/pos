# ---------------------------------------------------------------------------
# Cross-platform xalletd builds + code signing.
#
# Builds the Go daemon for a target OS with the right cgo/signing handling so
# the virtual-machine (vz) adapter and Authenticode/Darwin signing work per OS.
#
#   make build            # native daemon (ad-hoc signed on macOS)
#   make build-linux      # static Linux daemon
#   make build-macos      # macOS daemon (+ Apple signing)
#   make build-windows    # Windows daemon (+ optional signtool signing)
#   make sign-macos       # (re)sign an existing macOS binary
#   make notarize FILE=path/to.dmg   # submit + staple a dist for notarization
#
# Optional env:
#   MACOS_SIGNING_IDENTITY  real identity for prod signing (macOS)
#   WINDOWS_CERT_PFX/PASS/  signtool credentials (Windows)
#   XALLET_SKIP_SIGN=1      build without signing
.PHONY: build build-linux build-macos build-windows package-boundaries sign-macos notarize
NODE ?= node

build:
	$(NODE) bin/build-daemon.mjs --platform auto --arch auto

build-linux:
	$(NODE) bin/build-daemon.mjs --platform linux --arch auto

build-macos:
	$(NODE) bin/build-daemon.mjs --platform macos --arch auto

build-windows:
	$(NODE) bin/build-daemon.mjs --platform windows --arch auto

package-boundaries:
	cd pkg/backend && GOCACHE=$${XALLET_GO_CACHE:-/tmp/xallet-go-build-cache} go run ./cmd/xallet-package-boundary-check -root ../..

sign-macos:
	codesign --force --options runtime -s "$(MACOS_SIGNING_IDENTITY)" --entitlements pkg/backend/vz.entitlements "$(FILE)"

notarize:
	@test -n "$(FILE)" || (echo "FILE is required (e.g. make notarize FILE=dist/foo.dmg)"; exit 1)
	@test -n "$(MACOS_NOTARY_APPLE_ID)" || (echo "MACOS_NOTARY_APPLE_ID is required"; exit 1)
	@test -n "$(MACOS_NOTARY_TEAM_ID)" || (echo "MACOS_NOTARY_TEAM_ID is required"; exit 1)
	@test -n "$(MACOS_NOTARY_PASSWORD)" || (echo "MACOS_NOTARY_PASSWORD is required"; exit 1)
	xcrun notarytool submit "$(FILE)" --apple-id "$(MACOS_NOTARY_APPLE_ID)" --team-id "$(MACOS_NOTARY_TEAM_ID)" --password "$(MACOS_NOTARY_PASSWORD)" --wait
	xcrun stapler staple "$(FILE)"
