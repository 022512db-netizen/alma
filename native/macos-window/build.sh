#!/usr/bin/env bash
# Builds the prebuilt universal (arm64 + x86_64) N-API addon. Output is
# committed (vendor-style, like haptictool) so CI/packaging never needs
# node-gyp: `bash native/macos-window/build.sh`.
set -euo pipefail
cd "$(dirname "$0")"
NODE_INC="$(node -p "require('path').join(require('path').dirname(process.execPath), '..', 'include', 'node')")"
[ -f "$NODE_INC/node_api.h" ] || { echo "node_api.h not found under $NODE_INC" >&2; exit 1; }
# A stray CPLUS_INCLUDE_PATH/CFLAGS in the shell (CommandLineTools libc++ mixed
# into the Xcode toolchain) breaks <stdint.h>; build with a clean env.
env -u CPLUS_INCLUDE_PATH -u C_INCLUDE_PATH -u CFLAGS -u CXXFLAGS -u CPATH \
    xcrun clang++ -ObjC++ -std=c++17 -fobjc-arc -O2 -shared -undefined dynamic_lookup \
    -mmacosx-version-min=11.0 -arch arm64 -arch x86_64 \
    -I "$NODE_INC" -framework Cocoa \
    -o alma-macos-window.node alma_macos_window.mm
codesign --force --sign - alma-macos-window.node
lipo -info alma-macos-window.node
