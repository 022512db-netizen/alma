#!/bin/bash
# The local days CalTool writes for an event, checked without a calendar.
set -euo pipefail
cd "$(dirname "$0")"
out="$(mktemp -d)"
trap 'rm -rf "$out"' EXIT
swiftc src/days.swift test/main.swift -o "$out/test"
"$out/test"
