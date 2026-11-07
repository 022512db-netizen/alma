#!/bin/sh
# Copies the Electron renderer's locales into the native build (go:embed
# cannot reach outside the module). i18n_test.go fails while they differ.
set -eu
cd "$(dirname "$0")/.."
cp ../src/locales/en.json ../src/locales/ja.json ../src/locales/zh.json internal/i18n/locales/
