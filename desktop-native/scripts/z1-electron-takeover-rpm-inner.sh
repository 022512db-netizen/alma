#!/bin/bash
# The container half of z1-electron-takeover-rpm.sh: runs as root in a
# throwaway Fedora container with /work/release (the native release folder)
# and /work/fx (the Electron fixture's sources).
set -euo pipefail
port=$Z1_PORT
new=$Z1_NEW
old=0.4.472
sport=24932
t=/work/run
mkdir -p "$t"
step() { echo "== $*"; }
ok() { echo "ok: $*"; }
fail() {
	echo "FAIL: $*"
	if [ -n "${DIAG:-}" ]; then echo "-- diagnostics"; eval "$DIAG" || true; fi
	exit 1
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
killapps() {
	pkill -9 -f '/opt/(Alma|alma)/' 2>/dev/null || true
	pkill -9 -f 'server.mjs' 2>/dev/null || true
	sleep 1
}

if [ "${1:-}" = build ]; then
	# Origin's CI builds the rpm on Ubuntu (electron-builder's fpm 1.9.3
	# with Ubuntu's rpmbuild; Fedora 44's rpmbuild rejects its spec), so
	# this half runs in an ubuntu container.
	step "build the old Electron app $old (rpm, $(. /etc/os-release; echo "$PRETTY_NAME"))"
	export DEBIAN_FRONTEND=noninteractive
	apt-get update -qq >/dev/null && apt-get install -y -qq nodejs npm rpm >/dev/null
	(cd /work/fx && npm install --no-audit --no-fund --loglevel=error && node build.mjs &&
		Z1_FEED_URL="http://127.0.0.1:$port/" Z1_OUT="$t/old" npx electron-builder --linux rpm --x64 \
			--config electron-builder.config.cjs --publish never) >"$t/eb.log" 2>&1 || { tail -40 "$t/eb.log"; fail 'electron-builder'; }
	ls -la "$t/old"/*.rpm
	exit 0
fi

step 'packages'
cat /etc/os-release | grep PRETTY_NAME
dnf -y -q install python3 procps-ng findutils tar xorg-x11-server-Xvfb >/dev/null
rpm -q alma >/dev/null 2>&1 && fail 'alma is installed in the container'
oldrpm=$(ls /work/old/alma-$old-*.rpm)
rpmnew=$(ls /work/release/alma-$new-linux-*.rpm)
rpm -qp --qf '%{NAME} %{VERSION} %{ARCH}\n' "$oldrpm" "$rpmnew"
echo '-- native rpm scripts:'
rpm -qp --scripts "$rpmnew"
echo '-- native rpm requires:'
rpm -qp --requires "$rpmnew" | tr '\n' ' '
echo
grep -q "url: $(basename "$rpmnew")" /work/release/latest-linux.yml || fail 'latest-linux.yml lists no rpm'

python3 -m http.server --bind 127.0.0.1 "$port" --directory /work/release >"$t/http.log" 2>&1 &
Xvfb :99 -screen 0 1440x900x24 -nolisten tcp >"$t/xvfb.log" 2>&1 &
export DISPLAY=:99
waitfor 15 'the feed' sh -c "curl -fsS http://127.0.0.1:$port/latest-linux.yml | grep -q alma-native"

sandbox() {
	local h=$1
	mkdir -p "$h"/{.config,.cache,.local/share,data,tmp}
	export HOME=$h XDG_CONFIG_HOME=$h/.config XDG_CACHE_HOME=$h/.cache XDG_DATA_HOME=$h/.local/share
	export ALMA_PORT=$sport ALMA_DATA_DIR=$h/data Z1_SERVER_LOG=$h/server.log
	export Z1_USERDATA=$h/.config/alma Z1_LOG=$h/old.log TMPDIR=$h/tmp
}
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
check_native() {
	rpm -q alma
	[ "$(rpm -q --qf '%{VERSION}' alma)" = "$new" ] || fail "package version $(rpm -q alma)"
	[ "$(find /opt/Alma -mindepth 1 | tr '\n' ' ')" = '/opt/Alma/alma ' ] && [ "$(readlink /opt/Alma/alma)" = /opt/alma/alma ] || fail "/opt/Alma is not just the alma link: $(find /opt/Alma -mindepth 1 | head -20 | tr '\n' ' ') -> $(readlink /opt/Alma/alma)"
	[ "$(readlink -f /usr/bin/alma)" = /opt/alma/alma ] || fail "/usr/bin/alma -> $(readlink -f /usr/bin/alma) ($(ls -la /usr/bin/alma 2>&1))"
	alternatives --display alma >/dev/null 2>&1 && fail 'the alma alternative is left'
	ok "native: alma $new, /opt/Alma only the alma -> /opt/alma/alma link, /usr/bin/alma -> $(readlink /usr/bin/alma)"
}
install_old() {
	dnf -y install "$oldrpm" >"$t/dnf-old.log" 2>&1 || { cat "$t/dnf-old.log"; fail 'dnf install the Electron rpm'; }
	[ "$(readlink -f /usr/bin/alma)" = /opt/Alma/alma ] || fail "Electron's /usr/bin/alma -> $(readlink -f /usr/bin/alma)"
	ok "Electron: $(rpm -q alma), /usr/bin/alma -> $(readlink /usr/bin/alma) -> /opt/Alma/alma"
}
remove_alma() {
	killapps
	dnf -y remove alma >"$t/dnf-remove.log" 2>&1 || { cat "$t/dnf-remove.log"; fail 'dnf remove alma'; }
	for f in /opt/alma /opt/Alma /usr/bin/alma; do
		if [ -e "$f" ] || [ -L "$f" ]; then fail "$f is left after dnf remove"; fi
	done
	ok 'removed: no /opt/alma, /opt/Alma or /usr/bin/alma'
}

step "rpm: Electron $old, then dnf install of the native $new over it"
install_old
dnf -y install "$rpmnew" >"$t/dnf-new.log" 2>&1 || { cat "$t/dnf-new.log"; fail 'dnf install the native rpm'; }
grep -iE 'upgrad|alternatives|error|warn' "$t/dnf-new.log" || true
check_native
(
	sandbox /work/home1
	/usr/bin/alma >"$HOME/native.out" 2>&1 &
	DIAG='cat "$HOME/native.out"'
	waitfor 60 'the installed native app starts alma-server' logsays 'alma-server' "$Z1_SERVER_LOG"
	ok "/usr/bin/alma runs: $(tr '\n' ' ' <"$Z1_SERVER_LOG")"
)
remove_alma

step "RpmUpdater: the Electron $old rpm updates itself to the native $new rpm"
mkdir -p "$t/stub"
cat >"$t/stub/pkexec" <<'STUB'
#!/bin/sh
echo "pkexec stub: $*" >>"$Z1_PKEXEC_LOG"
[ "$1" = --disable-internal-agent ] && shift
"$@"
rc=$?
echo "pkexec stub: exit $rc" >>"$Z1_PKEXEC_LOG"
exit $rc
STUB
chmod +x "$t/stub/pkexec"
install_old
cat /opt/Alma/resources/package-type
echo
(
	sandbox /work/home2
	export PATH="$t/stub:$PATH" Z1_PKEXEC_LOG=$t/pkexec.log
	DIAG='cat "$Z1_LOG" "$HOME/old.out" "$Z1_PKEXEC_LOG"; rpm -q alma; ls -la /opt/Alma /opt/alma /usr/bin/alma; ls -laR "$HOME/.cache/alma-updater" 2>/dev/null; cat "$HOME/.config/alma/logs/"* 2>/dev/null | tail -40'
	Z1_SEED=1 Z1_INSTALL=now /usr/bin/alma --no-sandbox --disable-gpu >"$HOME/old.out" 2>&1 &
	waitfor 600 'the old app downloads and installs' logsays 'quitAndInstall\|FAIL' "$Z1_LOG"
	logsays FAIL "$Z1_LOG" && fail 'the old app'
	waitfor 300 'the install command ends' logsays 'pkexec stub: exit' "$Z1_PKEXEC_LOG"
	logsays 'pkexec stub: exit 0' "$Z1_PKEXEC_LOG" || fail 'the install command failed'
	cat "$Z1_PKEXEC_LOG"
	grep -q "dnf -y install .*alma-updater/pending/.*\.rpm" "$Z1_PKEXEC_LOG" || fail 'the updater did not run dnf install through pkexec'
	check_native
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
remove_alma
echo '-- feed requests:'
cat "$t/http.log"
echo "PASS: Electron $old rpm -> native $new rpm (dnf upgrade, RpmUpdater)"
