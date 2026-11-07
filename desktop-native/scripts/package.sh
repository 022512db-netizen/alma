#!/bin/sh
# Package the native Alma app (cmd/almapack; see PACKAGING.md).
#   scripts/package.sh -repo ~/alma -self-test
#   ALMA_MAC_SIGN_IDENTITY="Developer ID Application: … (TEAMID)" \
#   APPLE_KEYCHAIN_PROFILE=alma-notary scripts/package.sh -dmg
set -e
cd "$(dirname "$0")/.."
exec go run ./cmd/almapack "$@"
