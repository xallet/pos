.PHONY: gowa-pair-code

gowa-pair-code:
	@if [ -z "$(PHONE)" ]; then echo "PHONE is required (e.g. make gowa-pair-code PHONE=628912345678)"; exit 1; fi
	python3 infra/scripts/gowa_pair_code.py --phone $(PHONE) --base-url http://127.0.0.1:3003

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
.PHONY: build build-linux build-macos build-windows sign-macos notarize
NODE ?= node

build:
	$(NODE) infra/scripts/build-daemon.mjs --platform auto --arch auto

build-linux:
	$(NODE) infra/scripts/build-daemon.mjs --platform linux --arch auto

build-macos:
	$(NODE) infra/scripts/build-daemon.mjs --platform macos --arch auto

build-windows:
	$(NODE) infra/scripts/build-daemon.mjs --platform windows --arch auto

sign-macos:
	codesign --force --options runtime -s "$(MACOS_SIGNING_IDENTITY)" --entitlements backend/vz.entitlements "$(FILE)"

notarize:
	@test -n "$(FILE)" || (echo "FILE is required (e.g. make notarize FILE=dist/foo.dmg)"; exit 1)
	@test -n "$(MACOS_NOTARY_APPLE_ID)" || (echo "MACOS_NOTARY_APPLE_ID is required"; exit 1)
	@test -n "$(MACOS_NOTARY_TEAM_ID)" || (echo "MACOS_NOTARY_TEAM_ID is required"; exit 1)
	@test -n "$(MACOS_NOTARY_PASSWORD)" || (echo "MACOS_NOTARY_PASSWORD is required"; exit 1)
	xcrun notarytool submit "$(FILE)" --apple-id "$(MACOS_NOTARY_APPLE_ID)" --team-id "$(MACOS_NOTARY_TEAM_ID)" --password "$(MACOS_NOTARY_PASSWORD)" --wait
	xcrun stapler staple "$(FILE)"
