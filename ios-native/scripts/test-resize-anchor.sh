#!/bin/sh
# Compiles ResizeAnchor (plain Foundation) with its tests and runs them.
set -e
cd "$(dirname "$0")/.."
out="${TMPDIR:-/tmp}/resize-anchor-tests"
mkdir -p "$out"
cp Tests/ResizeAnchorTests.swift "$out/main.swift"
swiftc -O Alma/Chat/ResizeAnchor.swift "$out/main.swift" -o "$out/run"
"$out/run"
