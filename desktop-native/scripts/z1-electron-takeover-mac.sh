#!/bin/bash
# End-to-end check that an installed Electron Alma becomes the native app on
# macOS through Squirrel.Mac (PACKAGING.md, "Taking over Electron Alma"):
#
#   1. a throwaway self-signed code signing identity in a temporary keychain
#      stands in for the Developer ID: both apps are signed with it, so
#      Squirrel's check that the update satisfies the running app's
#      designated requirement (identifier com.yetone.alma + the same
#      certificate) is the real one;
#   2. packages the native app 0.5.0 (almapack, signed through a codesign
#      wrapper that uses the temporary keychain, not notarized) with its
#      latest-mac.yml pointing at a local server, and the old app: Electron 38
#      + electron-updater 6.6.2 running origin's auto-updater code
#      (z1-electron-fixture), 0.4.472;
#   3. puts the old app in a temporary Applications folder and runs it: it
#      finds 0.5.0, downloads the zip, hands it to Squirrel, and quits; on
#      quit ShipIt replaces Alma.app with the native app;
#   4. checks the bundle (identifier, versions, alma:// scheme, signature),
#      then starts the native app with a sandboxed HOME and checks it runs
#      alma-server and imports the Electron state.
#
#   mac-run -C <desktop-native> bash scripts/z1-electron-takeover-mac.sh
#
# Install on quit, not quitAndInstall(): ShipIt relaunches the app through
# LaunchServices, without this script's environment, so a relaunched app
# would use the real HOME. Nothing is published; the keychain is deleted and
# the keychain search list restored afterwards; per-user files the apps
# create outside the sandbox (ShipIt's cache, preferences, saved state) are
# removed when they were not there before.
set -euo pipefail
freeport() { python3 -c 'import socket; s = socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1])'; }
# Free ports by default: other runs on the test machines hold fixed ones.
port=${1:-$(freeport)}
sport=${2:-$(freeport)}
cd "$(dirname "$0")/.."
fixture=$PWD/scripts/z1-electron-fixture
old=0.4.472
new=0.5.0
arch=$(uname -m)
t=$(mktemp -d "${TMPDIR:-/tmp}/alma-z1-takeover.XXXXXX")
t=$(cd "$t" && pwd -P)
kc=$t/z1-e2e.keychain-db
kcpw=z1-e2e-$RANDOM$RANDOM
tag=z1e2e-$(basename "$t")
srv=
pass=
fail() {
	echo "FAIL: $*"
	if [ -n "${DIAG:-}" ]; then echo "-- diagnostics"; eval "$DIAG" || true; fi
	exit 1
}
step() { echo "== $*"; }
ok() { echo "ok: $*"; }
L=$HOME/Library
# Per-user paths outside the sandbox the apps may create (real HOME).
watched=("$L/Caches/com.yetone.alma.ShipIt" "$L/Caches/com.yetone.alma" "$L/Caches/alma-updater"
	"$L/Preferences/com.yetone.alma.plist" "$L/Saved Application State/com.yetone.alma.savedState"
	"$L/WebKit/com.yetone.alma" "$L/HTTPStorages/com.yetone.alma" "$L/HTTPStorages/com.yetone.alma.binarycookies"
	"$L/Application Support/alma" "$L/Application Support/alma-native" "$L/Logs/alma" "$L/Logs/Alma")
pre=()
for w in "${watched[@]}"; do [ -e "$w" ] && pre+=("$w"); done
existed() { local p; for p in "${pre[@]+"${pre[@]}"}"; do [ "$p" = "$1" ] && return 0; done; return 1; }
realdata="$L/Application Support/alma"
realsum() { [ -d "$realdata" ] && find "$realdata" -maxdepth 2 -exec stat -f '%N %m %z' {} + 2>/dev/null | shasum | cut -c1-12 || echo none; }
realbefore=$(realsum)
kclist=$(security list-keychains -d user | tr -d '"' | xargs)

ours() {
	ps -Eaxww -o pid=,command= 2>/dev/null | grep -F "Z1_E2E_TAG=$tag" | grep -v grep | awk '{print $1}' || true
	pgrep -f "$t/" 2>/dev/null || true
}
killours() { local p; for p in $(ours | sort -u); do [ "$p" != $$ ] && kill -9 "$p" 2>/dev/null || true; done; }
cleanup() {
	step 'clean up'
	[ -n "$srv" ] && kill "$srv" 2>/dev/null || true
	killours
	sleep 1
	killours
	if [ -f "$kc" ]; then security delete-keychain "$kc" 2>/dev/null || true; fi
	# shellcheck disable=SC2086
	security list-keychains -d user -s $kclist
	for w in "${watched[@]}"; do
		if [ -e "$w" ] && ! existed "$w"; then
			case $w in *.plist) defaults delete com.yetone.alma >/dev/null 2>&1 || true ;; esac
			rm -rf "$w"
			echo "removed $w (made by this run)"
		fi
	done
	/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister -u "$t/Applications/Alma.app" >/dev/null 2>&1 || true
	rm -rf "$t"
	left=
	[ -e "$t" ] && left="$left $t"
	[ -n "$(ours)" ] && left="$left processes"
	security list-keychains -d user | grep -q z1-e2e && left="$left keychain"
	[ "$(realsum)" = "$realbefore" ] || left="$left changed:$realdata"
	if [ -n "$left" ]; then echo "LEFT BEHIND:$left"; else echo "clean: keychain deleted, search list restored ($kclist), temp folder and processes gone, $realdata untouched"; fi
	[ -n "$pass" ] || exit 1
}
trap cleanup EXIT

step 'a throwaway code signing identity in a temporary keychain'
cat >"$t/cert.cnf" <<'EOF'
[req]
distinguished_name = dn
prompt = no
x509_extensions = ext
[dn]
CN = Alma Z1 E2E Throwaway
[ext]
basicConstraints = critical,CA:false
keyUsage = critical,digitalSignature
extendedKeyUsage = critical,codeSigning
EOF
openssl req -x509 -newkey rsa:2048 -nodes -days 2 -config "$t/cert.cnf" -keyout "$t/key.pem" -out "$t/cert.pem" 2>/dev/null
openssl pkcs12 -export -inkey "$t/key.pem" -in "$t/cert.pem" -out "$t/id.p12" -passout pass:z1 -name 'Alma Z1 E2E Throwaway'
security create-keychain -p "$kcpw" "$kc"
security set-keychain-settings "$kc"
security unlock-keychain -p "$kcpw" "$kc"
security import "$t/id.p12" -k "$kc" -P z1 -T /usr/bin/codesign >/dev/null
security set-key-partition-list -S apple-tool:,apple:,codesign: -s -k "$kcpw" "$kc" >/dev/null
hash=$(openssl x509 -in "$t/cert.pem" -noout -fingerprint -sha1 | sed 's/.*=//; s/://g')
security find-identity -p codesigning "$kc" | grep -q "$hash" || fail 'the identity is not in the keychain'
ok "identity $hash in $kc"

# codesign wrapper: any real identity becomes the throwaway one from the
# temporary keychain; secure timestamps (which need Apple's server and a
# Developer ID) are off.
mkdir -p "$t/bin"
cat >"$t/bin/codesign" <<EOF
#!/bin/bash
a=()
while [ \$# -gt 0 ]; do
	case "\$1" in
	--sign | -s) shift; if [ "\$1" = - ]; then a+=(--sign -); else a+=(--sign $hash --keychain "$kc"); fi ;;
	--timestamp) a+=(--timestamp=none) ;;
	*) a+=("\$1") ;;
	esac
	shift
done
exec /usr/bin/codesign "\${a[@]}"
EOF
chmod +x "$t/bin/codesign"
export PATH=$t/bin:$PATH

step 'build almapack and the native app (signed, not notarized)'
go build -o "$t/almapack" ./cmd/almapack
cp -R "$fixture/minirepo" "$t/minirepo"
(cd "$t/minirepo" && npm install --no-audit --no-fund --loglevel=error)
# The helper apps origin ships (x4_machelpers.go), as stand-ins.
for h in caltool/CalTool simtool/SimTool haptictool/HapticTool; do
	app=$t/minirepo/${h%/*}/${h#*/}.app
	mkdir -p "$app/Contents/MacOS"
	cp /usr/bin/true "$app/Contents/MacOS/${h#*/}"
	plutil -create xml1 "$app/Contents/Info.plist"
	plutil -insert CFBundleIdentifier -string "com.yetone.alma.z1e2e.${h%/*}" "$app/Contents/Info.plist"
	plutil -insert CFBundleExecutable -string "${h#*/}" "$app/Contents/Info.plist"
	plutil -insert CFBundlePackageType -string APPL "$app/Contents/Info.plist"
done
# almapack checks ALMA_MAC_SIGN_IDENTITY against `security find-identity -v
# -p codesigning`, which lists only trusted identities; trusting a
# certificate needs an authorization prompt. The test passes a string that
# output always has, and the wrapper signs with the throwaway identity.
ALMA_MAC_SIGN_IDENTITY='valid identities found' ALMA_SKIP_NOTARIZE=1 \
	"$t/almapack" -repo "$t/minirepo" -version $new -server-patches none -vendor none \
	-feed-url "http://127.0.0.1:$port/" -out "$t/native"
rel=$t/native/release
ls -la "$rel"
cat "$rel/latest-mac.yml"
zip=$(ls "$rel"/alma-$new-mac-arm64.zip)
grep -q "^path: $(basename "$zip")$" "$rel/latest-mac.yml" || fail 'latest-mac.yml path is not the arm64 zip'

step "build the old Electron app $old and sign it with the same identity"
mkdir -p "$t/fx"
(cd "$fixture" && tar cf - --exclude=./minirepo --exclude=./node_modules --exclude=./out --exclude=./dist .) | tar xf - -C "$t/fx"
(cd "$t/fx" && npm install --no-audit --no-fund --loglevel=error && node build.mjs &&
	CSC_IDENTITY_AUTO_DISCOVERY=false Z1_FEED_URL="http://127.0.0.1:$port/" Z1_OUT="$t/old" \
		npx electron-builder --mac dir --arm64 --config electron-builder.config.cjs --publish never)
oldapp=$(ls -d "$t"/old/mac*/Alma.app)
if [ ! -f "$oldapp/Contents/Resources/app-update.yml" ]; then
	# What electron-builder writes for the generic provider.
	printf 'provider: generic\nurl: http://127.0.0.1:%s/\nuseMultipleRangeRequest: false\nupdaterCacheDirName: alma-updater\n' "$port" >"$oldapp/Contents/Resources/app-update.yml"
fi
cat "$oldapp/Contents/Resources/app-update.yml"
codesign --force --deep --sign "$hash" "$oldapp"
codesign --verify --deep --strict "$oldapp"
ok "old app: $(codesign -dr - "$oldapp" 2>&1 | grep designated)"
mkdir -p "$t/Applications"
ditto "$oldapp" "$t/Applications/Alma.app"
app=$t/Applications/Alma.app

python3 -m http.server --bind 127.0.0.1 "$port" --directory "$rel" >"$t/http.log" 2>&1 &
srv=$!
n=75
until curl -fsS "http://127.0.0.1:$port/latest-mac.yml" 2>/dev/null | grep -q alma-native; do
	n=$((n - 1)); [ $n -gt 0 ] || fail "our feed is not on :$port"; sleep 0.2
done
sleep 1

h=$t/home
mkdir -p "$h/Library/Application Support" "$h/Library/Caches" "$h/data"
waitfor() { # seconds, description, command...
	local n=$(($1 * 5)) what=$2
	shift 2
	until "$@"; do
		n=$((n - 1))
		[ $n -gt 0 ] || fail "timed out: $what"
		sleep 0.2
	done
}
logsays() { grep -q "$1" "$2" 2>/dev/null; }
plist() { /usr/libexec/PlistBuddy -c "Print :$1" "$app/Contents/Info.plist" 2>/dev/null; }

step "run $old: seed its state, download $new, quit (Squirrel installs on quit)"
(
	export HOME=$h ALMA_PORT=$sport ALMA_DATA_DIR=$h/data Z1_SERVER_LOG=$h/server.log Z1_E2E_TAG=$tag
	export Z1_USERDATA="$h/Library/Application Support/alma" Z1_LOG=$h/old.log Z1_SEED=1 Z1_INSTALL=quit
	"$app/Contents/MacOS/Alma" >"$h/old.out" 2>&1 &
	echo $! >"$t/old.pid"
)
waitfor 600 'the old app downloads' logsays 'quitting\|FAIL' "$h/old.log"
cat "$h/old.log"
logsays FAIL "$h/old.log" && { cat "$h/old.out"; fail 'the old app'; }
waitfor 60 'the old app exits' sh -c "! kill -0 $(cat "$t/old.pid") 2>/dev/null"
DIAG='tail -40 "$h/old.out"; for f in "$L/Caches/com.yetone.alma.ShipIt"/*; do echo "--- $f"; case $f in *.plist) plutil -p "$f";; *) tail -60 "$f";; esac; done; ls -la "$t/Applications"; log show --last 5m --style compact --predicate "process == \"ShipIt\" OR eventMessage CONTAINS \"ShipIt\"" 2>/dev/null | tail -60'
waitfor 120 'ShipIt swaps in the native app' sh -c "[ \"\$(/usr/libexec/PlistBuddy -c 'Print :CFBundleShortVersionString' '$app/Contents/Info.plist' 2>/dev/null)\" = $new ]"
echo '-- feed requests:'
cat "$t/http.log"
[ -f "$L/Caches/com.yetone.alma.ShipIt/ShipIt_stderr.log" ] && tail -5 "$L/Caches/com.yetone.alma.ShipIt/ShipIt_stderr.log"

step 'check the bundle'
[ "$(plist CFBundleIdentifier)" = com.yetone.alma ] || fail "bundle id $(plist CFBundleIdentifier)"
[ "$(plist CFBundleVersion)" = $new ] || fail "CFBundleVersion $(plist CFBundleVersion)"
[ "$(plist CFBundleURLTypes:0:CFBundleURLSchemes:0)" = alma ] || fail "URL scheme $(plist CFBundleURLTypes:0:CFBundleURLSchemes:0)"
[ ! -e "$app/Contents/Frameworks/Electron Framework.framework" ] || fail 'Electron Framework is left in the bundle'
[ "$(ls "$t/Applications")" = Alma.app ] || fail "left in Applications: $(ls "$t/Applications")"
codesign --verify --deep --strict "$app" || fail 'signature'
auth=$(codesign -dvv "$app" 2>&1 | grep '^Authority=' | head -1)
[ "$auth" = 'Authority=Alma Z1 E2E Throwaway' ] || fail "signed by $auth"
ok "Alma.app: $(plist CFBundleIdentifier) $(plist CFBundleShortVersionString) ($(plist CFBundleVersion)), alma://, $auth, $(codesign -dr - "$app" 2>&1 | grep designated)"
ls "$app/Contents/Resources" | head -20

step 'start the native app (sandboxed HOME)'
(
	export HOME=$h ALMA_PORT=$sport ALMA_DATA_DIR=$h/data Z1_SERVER_LOG=$h/server.log Z1_E2E_TAG=$tag
	"$app/Contents/MacOS/$(plist CFBundleExecutable)" >"$h/native.out" 2>&1 &
)
waitfor 60 'the native app starts alma-server' logsays 'alma-server' "$h/server.log" || { cat "$h/native.out"; exit 1; }
curl -fsS "http://127.0.0.1:$sport/api/health"
echo
ok "native app runs: $(tr '\n' ' ' <"$h/server.log")"
waitfor 30 'import marker' test -f "$h/Library/Application Support/alma-native/electron-imported"
python3 - "$h" <<'EOF'
import json, sys
h = sys.argv[1] + '/Library/Application Support'
ws = json.load(open(f'{h}/Alma/window-state.json'))['main']
assert (ws['x'], ws['y'], ws['width'], ws['height']) == (77, 55, 1311, 822), ws
p = json.load(open(f'{h}/alma-native/ui-prefs.json', encoding='utf-8'))
assert p.get('alma.unreadThreadIds') == ['z1-a', 'z1-b'], p
assert p.get('草稿') == '你好', p
d = sys.argv[1] + '/data'
assert open(f'{d}/native-crew-panel-width.json').read() == '431'
assert '0.4.1' in open(f'{d}/native-local-storage.json').read()
print('ok: imported: window state', ws, '; localStorage, panel width, skipped version')
EOF
[ ! -e "$h/Library/Caches/alma-updater" ] || fail 'the alma-updater cache is left'
ok 'alma-updater cache removed'
pass=1
echo "PASS: Electron $old -> native $new on macOS (Squirrel.Mac, same designated requirement)"
