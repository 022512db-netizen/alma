#!/bin/bash
# End-to-end check that an installed Electron Alma becomes the native app on
# Linux (PACKAGING.md, "Taking over Electron Alma"):
#
#   AppImage: the old app (Electron 38 + electron-updater 6.6.2 running
#     origin's auto-updater code, z1-electron-fixture, 0.4.472) runs from
#     an AppImage, finds the native 0.5.0 on a local latest-linux.yml and
#     updates: AppImageUpdater swaps the file in place and, on
#     quitAndInstall(true, true), starts the native app, which imports the
#     Electron state. Then the install-on-quit path: AppImageUpdater runs the
#     new AppImage with APPIMAGE_EXIT_AFTER_INSTALL=true and waits for it, so
#     the native app must exit at once.
#   deb: the old app's deb (package alma, /opt/Alma, /usr/bin/alma through
#     update-alternatives) is upgraded with the native deb (the same package,
#     /opt/alma): /opt/Alma keeps only an alma link to /opt/alma/alma, /usr/bin/alma points at /opt/alma/alma, the
#     installed app starts; then the package is purged.
#   DebUpdater: the old app installed from its deb updates itself through
#     electron-updater's DebUpdater (pkexec is a stub over passwordless
#     sudo) and the native app imports its state.
#
#   wsl-run -C <desktop-native> bash scripts/z1-electron-takeover-linux.sh
#
# Nothing is published or signed. HOME and the XDG folders point into a
# temporary folder; the deb part needs passwordless sudo and refuses to run
# when an alma package, /opt/Alma, /opt/alma or /usr/bin/alma exists.
set -euo pipefail
freeport() { python3 -c 'import socket; s = socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1])'; }
# Free ports by default: other runs on the test machines hold fixed ones.
port=${1:-$(freeport)}
sport=${2:-$(freeport)}
cd "$(dirname "$0")/.."
fixture=$PWD/scripts/z1-electron-fixture
old=0.4.472
new=0.5.0
t=$(mktemp -d "${TMPDIR:-/tmp}/alma-z1-takeover.XXXXXX")
tag=z1e2e-$(basename "$t")
srv=
xvfb=
debinstalled=
pass=
fail() {
	echo "FAIL: $*"
	if [ -n "${DIAG:-}" ]; then echo "-- diagnostics"; eval "$DIAG" || true; fi
	exit 1
}
step() { echo "== $*"; }
ok() { echo "ok: $*"; }
# Processes of this run carry Z1_E2E_TAG in their environment.
ours() {
	for e in /proc/[0-9]*/environ; do
		if { tr '\0' '\n' <"$e"; } 2>/dev/null | grep -qx "Z1_E2E_TAG=$tag"; then
			p=${e#/proc/}
			echo "${p%/environ}"
		fi
	done
}
killours() {
	local p
	for p in $(ours); do kill -9 "$p" 2>/dev/null || true; done
}
cleanup() {
	step 'clean up'
	[ -n "$srv" ] && kill "$srv" 2>/dev/null || true
	[ -n "$xvfb" ] && kill "$xvfb" 2>/dev/null || true
	killours
	sleep 1
	killours
	if [ -n "$debinstalled" ]; then
		n=60
		while pgrep -x dpkg >/dev/null && [ $n -gt 0 ]; do n=$((n - 1)); sleep 1; done
		sudo dpkg -P alma >/dev/null 2>&1 || true
		sudo update-alternatives --remove-all alma >/dev/null 2>&1 || true
		sudo rm -rf /opt/Alma /opt/alma
		[ -L /usr/bin/alma ] && sudo rm -f /usr/bin/alma
	fi
	rm -rf "$t" 2>/dev/null || true
	left=
	dpkg -s alma >/dev/null 2>&1 && left="$left package-alma"
	for f in /opt/Alma /opt/alma /usr/bin/alma "$t"; do [ -e "$f" ] || [ -L "$f" ] && left="$left $f"; done
	[ -n "$(ours)" ] && left="$left processes"
	if [ -n "$left" ]; then echo "LEFT BEHIND:$left"; else echo 'clean: no package, links, processes or temp folder left'; fi
	[ -n "$pass" ] || exit 1
}
trap cleanup EXIT

# Preflight.
if dpkg -s alma >/dev/null 2>&1; then fail 'an alma package is installed: not touching it'; fi
for f in /opt/Alma /opt/alma /usr/bin/alma; do
	if [ -e "$f" ] || [ -L "$f" ]; then fail "$f exists: not touching it"; fi
done
sudo -n true || fail 'needs passwordless sudo'

step 'build almapack and the native app'
go build -o "$t/almapack" ./cmd/almapack
cp -r "$fixture/minirepo" "$t/minirepo"
(cd "$t/minirepo" && npm install --no-audit --no-fund --loglevel=error)
"$t/almapack" -repo "$t/minirepo" -version $new -server-patches none -vendor none -rpm=false \
	-feed-url "http://127.0.0.1:$port/" -out "$t/native"
rel=$t/native/release
ls -la "$rel"
cat "$rel/latest-linux.yml"
img=$(ls "$rel"/alma-$new-linux-*.AppImage)
deb=$(ls "$rel"/alma-$new-linux-*.deb)
grep -q "^path: $(basename "$img")$" "$rel/latest-linux.yml" || fail 'latest-linux.yml path is not the AppImage'

step "build the old Electron app $old"
mkdir -p "$t/fx"
(cd "$fixture" && tar cf - --exclude=./minirepo --exclude=./node_modules --exclude=./out --exclude=./dist .) | tar xf - -C "$t/fx"
(cd "$t/fx" && npm install --no-audit --no-fund --loglevel=error && node build.mjs &&
	Z1_FEED_URL="http://127.0.0.1:$port/" Z1_OUT="$t/old" npx electron-builder --linux deb AppImage --x64 \
		--config electron-builder.config.cjs --publish never)
oldimg=$(ls "$t/old"/alma-$old-linux-*.AppImage)
olddeb=$(ls "$t/old"/alma-$old-linux-*.deb)

python3 -m http.server --bind 127.0.0.1 "$port" --directory "$rel" >"$t/http.log" 2>&1 &
srv=$!
# One X server for the whole run: xvfb-run takes its server down when its
# child exits, and the old app's exit is exactly when the native one starts.
d=99
while [ -e "/tmp/.X$d-lock" ] || [ -e "/tmp/.X11-unix/X$d" ]; do d=$((d - 1)); done
Xvfb ":$d" -screen 0 1440x900x24 -nolisten tcp >"$t/xvfb.log" 2>&1 &
xvfb=$!
export DISPLAY=:$d
unset WAYLAND_DISPLAY
n=75
until curl -fsS "http://127.0.0.1:$port/latest-linux.yml" 2>/dev/null | grep -q alma-native; do
	n=$((n - 1)); [ $n -gt 0 ] || fail "our feed is not on :$port"; sleep 0.2
done
sleep 1

# The sandboxed environment both apps run in.
sandbox() {
	local h=$1
	mkdir -p "$h"/{.config,.cache,.local/share,data,tmp}
	export HOME=$h XDG_CONFIG_HOME=$h/.config XDG_CACHE_HOME=$h/.cache XDG_DATA_HOME=$h/.local/share
	export ALMA_PORT=$sport ALMA_DATA_DIR=$h/data Z1_SERVER_LOG=$h/server.log
	export Z1_USERDATA=$h/.config/alma Z1_LOG=$h/old.log Z1_E2E_TAG=$tag
	# The AppImage runtime extracts into $TMPDIR (appimage_extracted_*).
	export APPIMAGE_EXTRACT_AND_RUN=1 TMPDIR=$h/tmp
}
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
check_import() { # home
	local h=$1
	waitfor 30 'import marker' test -f "$h/.config/alma-native/electron-imported"
	python3 - "$h" <<'EOF'
import json, sys
h = sys.argv[1]
ws = json.load(open(f'{h}/.config/Alma/window-state.json'))['main']
assert (ws['x'], ws['y'], ws['width'], ws['height']) == (77, 55, 1311, 822), ws
p = json.load(open(f'{h}/.config/alma-native/ui-prefs.json', encoding='utf-8'))
assert p.get('alma.unreadThreadIds') == ['z1-a', 'z1-b'], p
assert p.get('草稿') == '你好', p
assert open(f'{h}/data/native-crew-panel-width.json').read() == '431'
assert '0.4.1' in open(f'{h}/data/native-local-storage.json').read()
print('ok: imported: window state', ws, '; localStorage, panel width, skipped version')
EOF
	[ ! -e "$h/.cache/alma-updater" ] || fail 'the alma-updater cache is left'
	ok 'alma-updater cache removed'
}
want=$(sha512sum "$img" | cut -d' ' -f1)

step "AppImage: $old -> $new with quitAndInstall (start after install)"
(
	sandbox "$t/home1"
	mkdir -p "$t/apps1"
	cp "$oldimg" "$t/apps1/Alma.AppImage"
	DIAG='cat "$Z1_LOG" "$HOME/old.out"; ls -la "$t/apps1"; ps -o pid,args -p "$(ours | tr "\n" ,)0" 2>/dev/null; cat "$Z1_SERVER_LOG" 2>/dev/null; ls "$HOME/.config/alma-native" "$HOME/.local/share" 2>/dev/null'
	Z1_SEED=1 Z1_INSTALL=now "$t/apps1/Alma.AppImage" --no-sandbox --disable-gpu >"$HOME/old.out" 2>&1 &
	waitfor 600 'the old app downloads and installs' logsays 'quitAndInstall\|FAIL' "$Z1_LOG"
	logsays FAIL "$Z1_LOG" && { cat "$Z1_LOG" "$HOME/old.out"; fail 'the old app'; }
	waitfor 60 'the AppImage is swapped' sh -c "[ \"\$(sha512sum '$t/apps1/Alma.AppImage' | cut -d' ' -f1)\" = $want ]"
	ok "$t/apps1/Alma.AppImage is now the native $new AppImage"
	[ "$(ls -A "$t/apps1")" = Alma.AppImage ] || fail "left in the folder: $(ls -A "$t/apps1")"
	[ -x "$t/apps1/Alma.AppImage" ] || fail 'not executable'
	waitfor 60 'the native app starts alma-server' logsays 'alma-server' "$Z1_SERVER_LOG"
	cat "$Z1_LOG"
	curl -fsS "http://127.0.0.1:$sport/api/health"
	echo
	ok "native app started by the updater: $(tr '\n' ' ' <"$Z1_SERVER_LOG")"
	check_import "$HOME"
)
killours
sleep 1

step "AppImage: $old -> $new on quit (APPIMAGE_EXIT_AFTER_INSTALL)"
(
	sandbox "$t/home2"
	mkdir -p "$t/apps2"
	cp "$oldimg" "$t/apps2/Alma.AppImage"
	DIAG='cat "$Z1_LOG" "$HOME/old.out"; ls -la "$t/apps2"'
	Z1_INSTALL=quit "$t/apps2/Alma.AppImage" --no-sandbox --disable-gpu >"$HOME/old.out" 2>&1 &
	xpid=$!
	waitfor 600 'the old app downloads' logsays 'quitting\|FAIL' "$Z1_LOG"
	logsays FAIL "$Z1_LOG" && { cat "$Z1_LOG" "$HOME/old.out"; fail 'the old app'; }
	# AppImageUpdater execFileSync()s the new AppImage: the old app's quit
	# waits for it, so it ends only once the native app has exited.
	waitfor 60 'the old app exits after installing' sh -c "! kill -0 $xpid 2>/dev/null"
	[ "$(sha512sum "$t/apps2/Alma.AppImage" | cut -d' ' -f1)" = "$want" ] || fail 'not swapped'
	[ ! -s "$Z1_SERVER_LOG" ] || fail "the native app ran its server under APPIMAGE_EXIT_AFTER_INSTALL: $(cat "$Z1_SERVER_LOG")"
	[ -z "$(ours)" ] || fail "processes left: $(ours | xargs ps -o pid,args -p)"
	cat "$Z1_LOG"
	ok 'swapped on quit; the native app exited at once (no server, no window, no process left)'
)

step "deb: Electron $old, then native $new over it"
dpkg-deb -f "$olddeb" Package Version Depends
debinstalled=1
sudo dpkg -i "$olddeb" >"$t/dpkg-old.log" 2>&1 || { cat "$t/dpkg-old.log"; fail 'dpkg -i the Electron deb'; }
[ "$(readlink -f /usr/bin/alma)" = /opt/Alma/alma ] || fail "Electron's /usr/bin/alma -> $(readlink -f /usr/bin/alma)"
ok "Electron: $(dpkg-query -W -f '${Package} ${Version}' alma), /usr/bin/alma -> $(readlink /usr/bin/alma) -> /opt/Alma/alma"
dpkg-deb -f "$deb" Package Version Depends
sudo dpkg -i "$deb" >"$t/dpkg-new.log" 2>&1 || { cat "$t/dpkg-new.log"; fail 'dpkg -i the native deb'; }
cat "$t/dpkg-new.log"
[ "$(dpkg-query -W -f '${Version}' alma)" = $new ] || fail "package version $(dpkg-query -W -f '${Version}' alma)"
[ "$(find /opt/Alma -mindepth 1 | tr '\n' ' ')" = '/opt/Alma/alma ' ] && [ "$(readlink /opt/Alma/alma)" = /opt/alma/alma ] || fail "/opt/Alma is not just the alma link: $(find /opt/Alma -mindepth 1 | head -20 | tr '\n' ' ') -> $(readlink /opt/Alma/alma)"
[ "$(readlink -f /usr/bin/alma)" = /opt/alma/alma ] || fail "/usr/bin/alma -> $(readlink -f /usr/bin/alma)"
update-alternatives --query alma >/dev/null 2>&1 && fail 'the alma alternative is left'
ok "native: alma $new, /opt/Alma only the alma -> /opt/alma/alma link, /usr/bin/alma -> $(readlink /usr/bin/alma)"
grep -h '^Exec=' /usr/share/applications/*.desktop 2>/dev/null | grep -i alma || true
(
	sandbox "$t/home3"
	/usr/bin/alma >"$HOME/native.out" 2>&1 &
	waitfor 60 'the installed native app starts alma-server' logsays 'alma-server' "$Z1_SERVER_LOG"
	ok "/usr/bin/alma runs: $(tr '\n' ' ' <"$Z1_SERVER_LOG")"
)
killours
sleep 1
sudo dpkg -P alma >"$t/dpkg-purge.log" 2>&1 || { cat "$t/dpkg-purge.log"; fail 'purge'; }
for f in /opt/alma /opt/Alma /usr/bin/alma; do
	if [ -e "$f" ] || [ -L "$f" ]; then fail "$f is left after the purge"; fi
done
debinstalled=
ok 'purged: no /opt/alma, no /usr/bin/alma'

# electron-updater's own deb path: DebUpdater downloads the native deb from
# the feed and, on quitAndInstall(true, true), runs
#   pkexec --disable-internal-agent /bin/bash -c 'dpkg -i <deb> || apt-get install -f -y'
# then app.relaunch()es its own exe. pkexec is a stub here that runs the
# command through passwordless sudo, as a password typed into polkit would.
step "DebUpdater: the Electron $old deb updates itself to the native $new deb"
mkdir -p "$t/stub"
cat >"$t/stub/pkexec" <<'STUB'
#!/bin/sh
echo "pkexec stub: $*" >>"$Z1_PKEXEC_LOG"
[ "$1" = --disable-internal-agent ] && shift
sudo -n "$@"
rc=$?
echo "pkexec stub: exit $rc" >>"$Z1_PKEXEC_LOG"
exit $rc
STUB
chmod +x "$t/stub/pkexec"
debinstalled=1
sudo dpkg -i "$olddeb" >"$t/dpkg-old2.log" 2>&1 || { cat "$t/dpkg-old2.log"; fail 'dpkg -i the Electron deb'; }
[ "$(readlink -f /usr/bin/alma)" = /opt/Alma/alma ] || fail "Electron's /usr/bin/alma -> $(readlink -f /usr/bin/alma)"
cat /opt/Alma/resources/package-type; echo
(
	sandbox "$t/home4"
	unset APPIMAGE_EXTRACT_AND_RUN
	export PATH="$t/stub:$PATH" Z1_PKEXEC_LOG=$t/pkexec.log
	DIAG='cat "$Z1_LOG" "$HOME/old.out" "$Z1_PKEXEC_LOG"; dpkg-query -W alma; ls -la /opt/Alma /opt/alma /usr/bin/alma; ls -laR "$HOME/.cache/alma-updater" 2>/dev/null'
	Z1_SEED=1 Z1_INSTALL=now /usr/bin/alma --no-sandbox --disable-gpu >"$HOME/old.out" 2>&1 &
	waitfor 600 'the old app downloads and installs' logsays 'quitAndInstall\|FAIL' "$Z1_LOG"
	logsays FAIL "$Z1_LOG" && fail 'the old app'
	# dpkg sets the version at unpack, before postinst: wait for the command.
	waitfor 180 'the install command ends' logsays 'pkexec stub: exit' "$Z1_PKEXEC_LOG"
	logsays 'pkexec stub: exit 0' "$Z1_PKEXEC_LOG" || fail 'the install command failed'
	[ "$(dpkg-query -W -f '${Version} ${Status}' alma)" = "$new install ok installed" ] || fail "package: $(dpkg-query -W -f '${Version} ${Status}' alma)"
	cat "$Z1_PKEXEC_LOG"
	grep -q "dpkg -i .*alma-updater/pending/.*\.deb" "$Z1_PKEXEC_LOG" || fail 'DebUpdater did not run dpkg -i through pkexec'
	[ "$(find /opt/Alma -mindepth 1 | tr '\n' ' ')" = '/opt/Alma/alma ' ] && [ "$(readlink /opt/Alma/alma)" = /opt/alma/alma ] || fail "/opt/Alma is not just the alma link: $(find /opt/Alma -mindepth 1 | head -20 | tr '\n' ' ') -> $(readlink /opt/Alma/alma)"
	[ "$(readlink -f /usr/bin/alma)" = /opt/alma/alma ] || fail "/usr/bin/alma -> $(readlink -f /usr/bin/alma)"
	ok "DebUpdater installed alma $new: /opt/Alma only the alma link, /usr/bin/alma -> /opt/alma/alma"
	cat "$Z1_LOG"
	# app.relaunch() runs the old exe, /opt/Alma/alma: the native package's
	# link to /opt/alma/alma. Nothing else starts the app here.
	waitfor 60 "the updater's relaunch starts the native alma-server" logsays 'alma-server' "$Z1_SERVER_LOG"
	grep -q '"execPath":"/opt/alma/alma-server/' "$Z1_SERVER_LOG" || fail "not the native server: $(cat "$Z1_SERVER_LOG")"
	ok "the updater's relaunch started the native app: $(tr '\n' ' ' <"$Z1_SERVER_LOG")"
	pgrep -af '/opt/(Alma|alma)/alma' || true
	curl -fsS "http://127.0.0.1:$sport/api/health"
	echo
	check_import "$HOME"
)
killours
sleep 1
sudo dpkg -P alma >"$t/dpkg-purge2.log" 2>&1 || { cat "$t/dpkg-purge2.log"; fail 'purge'; }
for f in /opt/alma /opt/Alma /usr/bin/alma; do
	if [ -e "$f" ] || [ -L "$f" ]; then fail "$f is left after the purge"; fi
done
debinstalled=
ok 'purged again'
echo '-- feed requests:'
cat "$t/http.log"
pass=1
echo "PASS: Electron $old -> native $new on Linux (AppImage now and on quit, deb upgrade, DebUpdater)"
