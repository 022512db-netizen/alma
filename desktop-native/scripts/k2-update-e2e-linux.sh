#!/bin/sh
# End-to-end check of the AppImage self-update on Linux (PACKAGING.md):
# packages version A and B with their AppImages, puts A's AppImage in a
# temporary folder, serves B's release folder on 127.0.0.1, has A update
# itself (the AppImage kind: download, sha512, AppImage check, the swap
# helper), then checks the file is now B's AppImage and self-tests it.
#   scripts/k2-update-e2e-linux.sh [alma repo] [port]
# Without a repo it packages scripts/z1-electron-fixture/minirepo (a fake
# server, no patches, no vendored tools). Run it in the Linux VM:
#   wsl-run -C desktop-native sh scripts/k2-update-e2e-linux.sh
set -eu
cd "$(dirname "$0")/.."
port=${2:-$(python3 -c 'import socket; s = socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1])')}
a=${ALMA_E2E_FROM:-0.0.1}
b=${ALMA_E2E_TO:-0.0.2}
arch=$(go env GOARCH)
garch=$([ "$arch" = amd64 ] && echo x86_64 || echo "$arch")
t=$(mktemp -d "${TMPDIR:-/tmp}/alma-k2-appimage.XXXXXX")
srv=
trap '[ -n "$srv" ] && kill $srv 2>/dev/null; rm -rf "$t"' EXIT
if [ -n "${1:-}" ]; then
	repo=$(cd "$1" && pwd)
	set --
else
	cp -r scripts/z1-electron-fixture/minirepo "$t/minirepo"
	(cd "$t/minirepo" && npm install --no-audit --no-fund --loglevel=error)
	repo=$t/minirepo
	set -- -server-patches none -vendor none
fi
go build -o "$t/almapack" ./cmd/almapack
"$t/almapack" -repo "$repo" -version "$a" -out "$t/a" -appimage "$@"
"$t/almapack" -repo "$repo" -version "$b" -out "$t/b" -appimage "$@"
"$t/almapack" -verify "$t/b/release"
imgA="$t/a/release/alma-$a-linux-$garch.AppImage"
imgB="$t/b/release/alma-$b-linux-$garch.AppImage"
grep -q "alma-$b-linux-$garch.AppImage" "$t/b/release/latest-linux.yml" || { echo "the feed lists no AppImage"; cat "$t/b/release/latest-linux.yml"; exit 1; }
mkdir -p "$t/install" "$t/home"
cp "$imgA" "$t/install/Alma.AppImage"
app="$t/install/Alma.AppImage"
python3 -m http.server --bind 127.0.0.1 "$port" --directory "$t/b/release" >"$t/http.log" 2>&1 &
srv=$!
sleep 1
# No FUSE needed: the type 2 runtime extracts itself and sets $APPIMAGE.
export APPIMAGE_EXTRACT_AND_RUN=1
# ge1: an exit that is no normal quit (a crash) installs nothing, as
# electron-updater installs from the quit event only.
echo "== $a: --self-test --update, exiting without a normal quit"
HOME="$t/home" ALMA_SELFTEST_NO_QUIT=1 "$app" --self-test --update "http://127.0.0.1:$port/" >"$t/noquit.json"
grep -q '"ok": true' "$t/noquit.json" && grep -q '"quit": false' "$t/noquit.json" || { cat "$t/noquit.json"; exit 1; }
sleep 3
[ "$(ls -A "$t/install")" = "Alma.AppImage" ] && cmp -s "$app" "$imgA" || { echo "installed without a normal quit"; ls -la "$t/install"; exit 1; }
echo "== $a: --self-test --update http://127.0.0.1:$port/"
HOME="$t/home" "$app" --self-test --update "http://127.0.0.1:$port/" | tee "$t/update.json"
grep -q '"ok": true' "$t/update.json"
grep -q '"quit": true' "$t/update.json"
want=$(sha512sum "$imgB" | cut -d' ' -f1)
i=0
while [ "$(sha512sum "$app" | cut -d' ' -f1)" != "$want" ]; do
	i=$((i + 1))
	[ $i -lt 150 ] || { echo "not swapped in"; ls -la "$t/install"; exit 1; }
	sleep 0.2
done
echo "== swapped in: $app is $b's AppImage"
sleep 1
left=$(ls -A "$t/install")
[ "$left" = "Alma.AppImage" ] || { echo "left behind: $left"; exit 1; }
[ -x "$app" ] || { echo "not executable"; exit 1; }
echo "== $b: --self-test"
HOME="$t/home" ALMA_SELFTEST_REPORT="$t/report.json" "$app" --self-test >/dev/null
grep -q "\"version\": \"$b\"" "$t/report.json" || { echo "the updated AppImage is not $b"; cat "$t/report.json"; exit 1; }
grep -q '"ok": true' "$t/report.json" || { cat "$t/report.json"; exit 1; }

# A versioned file name follows the version: Alma-<a>.AppImage becomes
# Alma-<b>.AppImage.
rm -rf "$t/install" && mkdir -p "$t/install"
cp "$imgA" "$t/install/Alma-$a.AppImage"
HOME="$t/home" "$t/install/Alma-$a.AppImage" --self-test --update "http://127.0.0.1:$port/" >/dev/null
i=0
until [ "$(ls -A "$t/install")" = "Alma-$b.AppImage" ]; do
	i=$((i + 1))
	[ $i -lt 150 ] || { echo "not renamed"; ls -la "$t/install"; exit 1; }
	sleep 0.2
done
[ "$(sha512sum "$t/install/Alma-$b.AppImage" | cut -d' ' -f1)" = "$want" ]
echo "== renamed: Alma-$a.AppImage -> Alma-$b.AppImage"
echo "== feed requests:"; cat "$t/http.log"
echo "PASS: AppImage $a -> $b"
