#!/bin/sh
# Startup golden (G18c): one seeded database (alma-schema startupfixture:
# stale tool states, stuck generations, NULL fields, un-normalized
# providers, messages for an FTS rebuild, a no-image gallery candidate)
# is started by the full server in each mode, and the rows the startup and
# data steps touch are dumped (alma-schema datadump). node twice, go, and go
# with the kill switch (ALMA_NODE_GEN_STARTUP=1) must be byte-identical; in
# go mode Node's own steps must have found nothing to do. Go's steps alone
# (alma-schema migrate + startup) must give the same rows.
#   sh server-go/scripts/startup-golden.sh   (from the repo root; needs the
#   contract build tree: CT_CACHE, default ~/.cache/alma-ct, with
#   bin/server.mjs and alma-server built by contract.sh go)
set -eu
root=$(cd "$(dirname "$0")/../.." && pwd)
cache=${CT_CACHE:-$HOME/.cache/alma-ct}
tree=$cache/tree
port=${CT_PORT:-23671}
work=$(mktemp -d)
pid=
# stop: the server (go mode: alma-server, which stops its Node child) and
# whatever it started, then wait for the port to be free.
stop() {
	if [ -n "$pid" ]; then
		kids=$(pgrep -P "$pid" 2>/dev/null || true)
		kill "$pid" 2>/dev/null || true
		wait "$pid" 2>/dev/null || true
		for c in $kids; do kill "$c" 2>/dev/null || true; done
		pid=
		i=0
		while lsof -nP -iTCP:$port -sTCP:LISTEN >/dev/null 2>&1 && [ $i -lt 50 ]; do sleep 0.2; i=$((i + 1)); done
	fi
}
trap 'stop; rm -rf "$work"' EXIT INT TERM
(cd "$root/server-go" && go build -o "$work/alma-schema" ./cmd/alma-schema && go build -o "$work/alma-server" ./cmd/alma-server)
S=$work/alma-schema
# As contract.sh: nothing reaches a real service.
export TZ=Asia/Shanghai
export ALMA_TEST_AUTH_BASE=http://127.0.0.1:9 ALMA_TEST_MODELS_DEV=$root/server-go/contract/testdata/models-dev.json
export ALMA_TEST_PLUGIN_REGISTRY_URL=http://127.0.0.1:9/registry.json ALMA_PRESENTATION_RENDERER_PATH=$work/no-renderer
export ALMA_TEST_BUN_PATH=$work/no-bun ALMA_TEST_COMPUTER_USE_HELPER=$work/no-cu ALMA_TOOL_APPROVAL=auto
unset XDG_STATE_HOME XDG_CONFIG_HOME XDG_DATA_HOME HERDR_SESSION HERDR_SOCKET_PATH HERDR_SOCKET HC_SOCKET HC_SESSION
$S migrate "$work/seed.db" >/dev/null
$S startupfixture "$work/seed.db"
if lsof -nP -iTCP:$port -sTCP:LISTEN >/dev/null 2>&1; then echo "port $port is already serving; set CT_PORT"; exit 1; fi
fail=0
# boot <name> <mode> <node-steps> [env...]: start the server on a copy of
# the seed, wait for Node's post-listen steps (and, when Node runs the
# startup steps, its async NULL-field fix), stop, dump.
boot() {
	name=$1 mode=$2 nodesteps=$3
	shift 3
	sb=$work/$name
	mkdir -p "$sb/data" "$sb/home"
	cp "$work/seed.db" "$sb/data/chat_threads.db"
	cd "$tree"
	case $mode in
	node) env "$@" HOME="$sb/home" SHELL=/bin/sh ALMA_DATA_DIR="$sb/data" ALMA_PORT=$port node bin/server.mjs >"$sb/log" 2>&1 &
		;;
	go) env "$@" HOME="$sb/home" SHELL=/bin/sh ALMA_DATA_DIR="$sb/data" ALMA_PORT=$port ALMA_NODE_SERVER="$tree/bin/server.mjs" \
		"$work/alma-server" >"$sb/log" 2>&1 &
		;;
	esac
	pid=$!
	i=0
	until grep -q 'post-listen steps done' "$sb/log" 2>/dev/null && { [ "$nodesteps" = 0 ] || grep -q 'NULL field fix' "$sb/log"; }; do
		i=$((i + 1))
		if [ $i -gt 600 ]; then
			echo "$name: startup steps did not finish"
			tail -30 "$sb/log"
			exit 1
		fi
		sleep 0.2
	done
	sleep 2
	stop
	$S datadump "$sb/data/chat_threads.db" >"$sb/dump"
}
same() {
	if cmp -s "$1" "$2"; then echo "ok   $3"; else echo "DIFF $3"; diff "$1" "$2" | head -40; fail=1; fi
}
count() { grep -c "$1" "$2" || true; }
boot n1 node 1
boot n2 node 1
boot g go 0
boot k go 1 ALMA_NODE_GEN_STARTUP=1
boot r go 0 ALMA_NODE_GEN_READY=1
cp "$work/seed.db" "$work/gonly.db"
$S migrate "$work/gonly.db"
$S startup "$work/gonly.db"
# Node's every-launch reindexObjectBodies (skill and agent bodies' links,
# source 'body') stays in Node: left out of this one comparison.
$S datadump "$work/gonly.db" | grep -v ' | body | body | ' >"$work/gonly.dump"
grep -v ' | body | body | ' "$work/n1/dump" >"$work/n1.nobody"
same "$work/n1/dump" "$work/n2/dump" "node twice"
same "$work/n1/dump" "$work/g/dump" "node vs go"
same "$work/n1/dump" "$work/k/dump" "node vs go kill switch"
same "$work/n1/dump" "$work/r/dump" "node vs go ready kill switch"
same "$work/n1.nobody" "$work/gonly.dump" "node vs Go's steps alone (but reindexObjectBodies)"
# What did the work: Node in node mode and under the kill switch, Go in go mode.
for pat in '\[Startup\] Fixed 2 messages' 'Reset 2 stuck generation' 'NULL field fix: 1 row'; do
	n=$(count "$pat" "$work/n1/log") g=$(count "$pat" "$work/g/log") k=$(count "$pat" "$work/k/log")
	if [ "$n" -ge 1 ] && [ "$g" = 0 ] && [ "$k" -ge 1 ]; then echo "ok   Node-only in node mode: $pat"; else echo "FAIL $pat: node=$n go=$g kill=$k"; fail=1; fi
done
# The schema steps are Go's under the startup kill switch too (theirs is
# ALMA_NODE_GEN_SCHEMA).
for pat in 'FTS rebuild needed' 'Added missing enabled model'; do
	n=$(count "$pat" "$work/n1/log") g=$(count "$pat" "$work/g/log") k=$(count "$pat" "$work/k/log")
	if [ "$n" -ge 1 ] && [ "$g" = 0 ] && [ "$k" = 0 ]; then echo "ok   schema step Node's only in node mode: $pat"; else echo "FAIL $pat: node=$n go=$g kill=$k"; fail=1; fi
done
for pat in '\[startup\] fixed 2 messages' '\[startup\] reset 2 stuck generation' 'database migrated in Go'; do
	g=$(count "$pat" "$work/g/log")
	if [ "$g" -ge 1 ]; then echo "ok   go: $pat"; else echo "FAIL go: no $pat"; fail=1; fi
done
if grep -q 'left to Node' "$work/g/log"; then echo "FAIL go left steps to Node:"; grep 'left to Node' "$work/g/log"; fail=1; fi
# Node's resume pass sees the same threads, from the handoff in go mode.
for f in n1 g k r; do grep -o '\[StartupRecovery\] \(Found [0-9]* thread(s)\|No stuck generations\)[^"]*' "$work/$f/log" >"$work/$f.rec" || true; done
same "$work/n1.rec" "$work/g.rec" "resume pass: node vs go"
same "$work/n1.rec" "$work/k.rec" "resume pass: node vs kill switch"
[ -s "$work/n1.rec" ] || { echo "FAIL no resume-pass line"; fail=1; }
cat "$work/n1.rec"
[ -e "$work/g/data/.go-startup-reset.json" ] && { echo "FAIL handoff file left behind"; fail=1; }
# G18d: go mode serves before Node and Node skips the steps Go ran; the
# ready kill switch (and the startup one) waits for Node as before.
g=$(count 'serving before Node' "$work/g/log") r=$(count 'serving before Node' "$work/r/log") k=$(count 'serving before Node' "$work/k/log")
if [ "$g" = 1 ] && [ "$r" = 0 ] && [ "$k" = 0 ]; then echo "ok   serves before Node only in go mode"; else echo "FAIL serving before Node: go=$g ready-kill=$r startup-kill=$k"; fail=1; fi
same "$work/n1.rec" "$work/r.rec" "resume pass: node vs ready kill switch"
for f in g r k; do [ -e "$work/$f/data/.go-startup-done" ] && { echo "FAIL $f: startup-done marker left behind"; fail=1; }; done
[ "${STARTUP_GOLDEN_SHOW:-}" = 1 ] && cat "$work/n1/dump"
exit $fail
