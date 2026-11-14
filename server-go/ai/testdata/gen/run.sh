#!/bin/sh
# Installs the exact SDK versions into a scratch dir outside the tree
# (~/ai-golden-deps on the machine running this) and runs every generator.
# Usage (from server-go/ai/testdata/gen): sh run.sh [generator.mjs ...]
set -eu
here=$(cd "$(dirname "$0")" && pwd)
deps=${AI_GOLDEN_DEPS:-$HOME/ai-golden-deps}
mkdir -p "$deps"
if ! cmp -s "$here/package.json" "$deps/package.json"; then
  cp "$here/package.json" "$deps/package.json"
  (cd "$deps" && npm install --no-audit --no-fund --silent)
fi
rm -f "$here/node_modules"
ln -s "$deps/node_modules" "$here/node_modules"
if [ $# -eq 0 ]; then set -- $(cd "$here" && ls *.mjs | grep -v '^lib\.mjs$'); fi
for g in "$@"; do
  echo "== $g"
  (cd "$here" && node "$g")
done
