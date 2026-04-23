#!/bin/bash
# Build EchoApp.app (bgclick-rev skill Phase 7 test target).
# Output: EchoApp/EchoApp.app, adhoc-signed, bundle id com.demo.EchoApp.
set -euo pipefail
cd "$(dirname "$0")"

APP=EchoApp.app
rm -rf "$APP"
mkdir -p "$APP/Contents/MacOS"

xcrun swiftc \
    -parse-as-library \
    -O \
    -target arm64-apple-macos13 \
    -framework AppKit -framework SwiftUI \
    -o "$APP/Contents/MacOS/EchoApp" \
    main.swift

cp Info.plist "$APP/Contents/Info.plist"

codesign --force --sign - "$APP"

echo
echo "built: $(pwd)/$APP"
codesign -d --entitlements - "$APP" 2>&1 | head -5
echo "run:   open $(pwd)/$APP"
