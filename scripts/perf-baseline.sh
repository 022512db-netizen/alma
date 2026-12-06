#!/usr/bin/env bash
# Unified reproducible cross-platform performance baseline runner (PR-0).
# Runs each suite sequentially to avoid CPU/memory contention across measurements.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

echo "=== ALMA CROSS-PLATFORM PERFORMANCE BASELINE ==="
echo "timestamp=$(date -u +%Y-%m-%dT%H:%M:%SZ)"
echo "host=$(hostname)"
echo "commit=$(git rev-parse --short HEAD)"
if command -v sysctl >/dev/null 2>&1; then
  echo "cpu=$(sysctl -n machdep.cpu.brand_string 2>/dev/null || uname -m)"
  echo "cores=$(sysctl -n hw.ncpu 2>/dev/null || nproc)"
  echo "load=$(sysctl -n vm.loadavg 2>/dev/null || true)"
fi

echo ""
echo "--- [1/6] Backend Node.js (electron/perf-baseline.etest.ts) ---"
ALMA_PERF_BASELINE=1 pnpm exec vitest run --config vitest.native.config.ts electron/perf-baseline.etest.ts --reporter=verbose

echo ""
echo "--- [2/6] Backend Go (server-go/internal/perfbaseline) ---"
(cd server-go && go test -run='^$' -bench=BenchmarkBaseline -benchmem -benchtime=5x ./internal/perfbaseline/)

echo ""
echo "--- [3/6] Desktop Native (desktop-native/internal/app) ---"
(cd desktop-native && go test -run='^$' -bench=BenchmarkBaseline -benchmem -benchtime=20x ./internal/app/)
(cd desktop-native && MYGO_PERF=1 go test -v -run='TestFrameBudget' ./internal/app/)

echo ""
echo "--- [4/6] Android Native (android-native PerfBaselineTest) ---"
if [ -n "${JAVA_HOME:-}" ] || [ -d "$HOME/.local/share/mise/installs/java/temurin-17" ]; then
  export JAVA_HOME="${JAVA_HOME:-$HOME/.local/share/mise/installs/java/temurin-17}"
  export ANDROID_HOME="${ANDROID_HOME:-$HOME/Library/Android/sdk}"
  (cd android-native && ALMA_PERF_BASELINE=1 ./gradlew :app:testDebugUnitTest --tests me.yetone.alma.PerfBaselineTest --rerun-tasks --info --console=plain | grep -E "ANDROID BASELINE|A[1-4][a-z]? \||BUILD ")
else
  echo "SKIP Android: JAVA_HOME not set"
fi

echo ""
echo "--- [5/6] iOS Native Release -O Algorithms (ios-native/scripts/perf-baseline.swift) ---"
if command -v swiftc >/dev/null 2>&1; then
  TMP_IOS_BIN="$(mktemp /tmp/alma-ios-perf.XXXXXX)"
  trap 'rm -f "$TMP_IOS_BIN"' EXIT
  swiftc -O -enable-bare-slash-regex ios-native/scripts/perf-baseline.swift -o "$TMP_IOS_BIN"
  "$TMP_IOS_BIN"
  rm -f "$TMP_IOS_BIN"
else
  echo "SKIP iOS: swiftc unavailable"
fi

echo ""
echo "--- [6/6] macOS Computer-Use (computer-use/scripts/perf-baseline.swift) ---"
if [ "$(uname -s)" = "Darwin" ] && command -v swift >/dev/null 2>&1; then
  swift computer-use/scripts/perf-baseline.swift
else
  echo "SKIP Computer-Use: macOS swift unavailable"
fi
