#!/bin/sh
# Reference screenshots of the Electron renderer (as alma-server's web UI).
#   mac-run -C <repo> sh desktop-native/scripts/reference.sh
set -eu
root=$(pwd)
pnpm install --frozen-lockfile >/tmp/alma-ref-install.log 2>&1 || true
pnpm rebuild:node >/tmp/alma-ref-rebuild.log 2>&1 || { tail -30 /tmp/alma-ref-rebuild.log; exit 1; }
pnpm build:server >/tmp/alma-ref-build.log 2>&1 || { tail -30 /tmp/alma-ref-build.log; exit 1; }
pnpm build:web >/tmp/alma-ref-web.log 2>&1 || { tail -30 /tmp/alma-ref-web.log; exit 1; }
sandbox=$(mktemp -d)
port=${REF_PORT:-23572}
out=${REF_OUT:-$HOME/alma-ref-shots}
rm -rf "$out"; mkdir -p "$out"
HOME=$sandbox ALMA_DATA_DIR=$sandbox/data ALMA_PORT=$port ALMA_WEB_DIR=$root/web/dist node bin/server.mjs >"$sandbox/server.log" 2>&1 &
pid=$!
trap 'kill $pid 2>/dev/null; wait $pid 2>/dev/null; rm -rf "$sandbox"' EXIT
i=0
until curl -fs "http://127.0.0.1:$port/api/health" >/dev/null 2>&1; do
	i=$((i + 1)); [ $i -gt 300 ] && { tail -40 "$sandbox/server.log"; exit 1; }; sleep 0.2
done
cp desktop-native/scripts/reference.mjs "$sandbox/reference.mjs"
node "$sandbox/reference.mjs" "http://127.0.0.1:$port" "$out"
echo "out: $out"
