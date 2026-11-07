#!/bin/bash
# End-to-end check that Electron Alma's rpm becomes the native app's rpm
# (PACKAGING.md, "Taking over Electron Alma"), in a throwaway Fedora
# container so no machine's rpm database is touched:
#
#   rpm upgrade: the old app's rpm (package alma, /opt/Alma, /usr/bin/alma
#     through alternatives) is upgraded with `dnf install` of the native rpm
#     (the same package, /opt/alma): /opt/Alma keeps only an alma link to /opt/alma/alma, /usr/bin/alma points at
#     /opt/alma/alma, the installed app starts; then the package is removed.
#   RpmUpdater: the old app (z1-electron-fixture: Electron + electron-updater
#     6.6.2 with origin's updater code and its RpmUpdater patch) installed
#     from its rpm updates itself from a local latest-linux.yml: dnf installs
#     the native rpm through pkexec (a stub; the container runs as root) and
#     the native app imports the Electron state.
#
#   wsl-run -C <desktop-native> bash scripts/z1-electron-takeover-rpm.sh [image [builder image]]
#
# The native rpm is built here (almapack, minirepo); the old Electron rpm is
# built in an Ubuntu container, as origin's CI does. The container is
# removed afterwards; an image this script had to pull is removed too.
set -euo pipefail
image=${1:-fedora:44}
builder=${2:-ubuntu:24.04}
cd "$(dirname "$0")/.."
docker=${DOCKER:-"/mnt/c/Program Files/Docker/Docker/resources/bin/docker.exe"}
command -v docker >/dev/null 2>&1 && [ -z "${DOCKER:-}" ] && docker version >/dev/null 2>&1 && docker=docker
fixture=$PWD/scripts/z1-electron-fixture
new=0.5.0
port=24931 # inside the container
t=$(mktemp -d "${TMPDIR:-/tmp}/alma-z1-rpm.XXXXXX")
name=alma-z1-rpm-$(basename "$t" | tr 'A-Z.' 'a-z-')
pulled=
pass=
cleanup() {
	echo "== clean up"
	"$docker" rm -f "$name" "$name-build" >/dev/null 2>&1 || true
	for i in $pulled; do "$docker" rmi "$i" >/dev/null 2>&1 || true; done
	rm -rf "$t"
	left=
	"$docker" ps -a --format '{{.Names}}' | grep -q "^$name" && left="$left container-$name"
	for i in $pulled; do "$docker" image inspect "$i" >/dev/null 2>&1 && left="$left image-$i"; done
	[ -e "$t" ] && left="$left $t"
	if [ -n "$left" ]; then echo "LEFT BEHIND:$left"; else echo 'clean: no container, pulled image or temp folder left'; fi
	[ -n "$pass" ] || exit 1
}
trap cleanup EXIT

"$docker" version --format 'docker {{.Server.Version}} ({{.Server.Os}})'
for i in "$image" "$builder"; do
	if ! "$docker" image inspect "$i" >/dev/null 2>&1; then
		"$docker" pull "$i"
		pulled="$pulled $i"
	fi
done

echo "== build the native $new"
go build -o "$t/almapack" ./cmd/almapack
cp -r "$fixture/minirepo" "$t/minirepo"
(cd "$t/minirepo" && npm install --no-audit --no-fund --loglevel=error)
"$t/almapack" -repo "$t/minirepo" -version $new -server-patches none -vendor none \
	-feed-url "http://127.0.0.1:$port/" -out "$t/native"
mkdir -p "$t/ctx/fx"
cp -r "$t/native/release" "$t/ctx/release"
(cd "$fixture" && tar cf - --exclude=./minirepo --exclude=./node_modules --exclude=./out --exclude=./dist .) | tar xf - -C "$t/ctx/fx"
cp scripts/z1-electron-takeover-rpm-inner.sh "$t/ctx/inner.sh"
ls -la "$t/ctx/release"

echo "== builder container $name-build ($builder)"
"$docker" run -d --name "$name-build" "$builder" sleep infinity >/dev/null
tar cf - -C "$t/ctx" fx inner.sh | "$docker" exec -i "$name-build" sh -c 'mkdir -p /work && tar xf - -C /work'
"$docker" exec -e Z1_PORT=$port -e Z1_NEW=$new "$name-build" bash /work/inner.sh build
mkdir -p "$t/ctx/old"
"$docker" exec "$name-build" sh -c 'cd /work/run/old && tar cf - *.rpm' | tar xf - -C "$t/ctx/old"
"$docker" rm -f "$name-build" >/dev/null
rm -rf "$t/ctx/fx"

echo "== container $name ($image)"
"$docker" run -d --name "$name" --shm-size=1g "$image" sleep infinity >/dev/null
tar cf - -C "$t/ctx" . | "$docker" exec -i "$name" sh -c 'mkdir -p /work && tar xf - -C /work'
"$docker" exec -e Z1_PORT=$port -e Z1_NEW=$new "$name" bash /work/inner.sh
pass=1
