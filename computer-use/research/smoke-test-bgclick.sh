#!/bin/bash
# Smoke test: verify bgclick-rev reproduction against EchoApp.
#
# Pass criteria (bgclick-rev Phase 7):
#   1. EchoApp counter increments per click
#   2. Clicker app (the terminal running this script) stays frontmost
#   3. EchoApp's NSApp.isActive stays false
#   4. EchoApp sees NSWindowDidBecomeKey only, not NSApplicationDidBecomeActive
#
# Run:  bash research/smoke-test-bgclick.sh
set -euo pipefail
cd "$(dirname "$0")/.."

ECHO_APP="$PWD/EchoApp/EchoApp.app/Contents/MacOS/EchoApp"
DAEMON="$PWD/Alma Computer Use.app/Contents/MacOS/AlmaComputerUse"
SOCK="/tmp/alma-cu-bgclick-smoke.sock"
ECHO_LOG="/tmp/alma-cu-bgclick-echo.log"

[[ -x "$ECHO_APP" ]] || { echo "Build EchoApp first: cd EchoApp && bash build.sh"; exit 1; }
[[ -x "$DAEMON" ]] || { echo "Build alma first: bash build.sh"; exit 1; }

cleanup() {
    kill %1 2>/dev/null || true
    kill %2 2>/dev/null || true
    wait 2>/dev/null || true
    rm -f "$SOCK"
}
trap cleanup EXIT

rm -f "$SOCK" "$ECHO_LOG"
echo ">>> 1. launching EchoApp in background"
"$ECHO_APP" 2>"$ECHO_LOG" &
ECHO_PID=$!
sleep 1.2
[[ -d "/proc/$ECHO_PID" || $(ps -p "$ECHO_PID" -o pid=) ]] || { echo "EchoApp died immediately"; cat "$ECHO_LOG"; exit 1; }

echo ">>> 2. getting EchoApp window bounds"
# Ask System Events for the AX position/size of EchoApp's first window.
# Position is AX coords (top-left origin, points), matching CG screen coords.
read -r POS_X POS_Y SIZ_W SIZ_H <<EOF
$(osascript -e '
tell application "System Events"
  tell process "EchoApp"
    set p to position of window 1
    set s to size of window 1
    return (item 1 of p as text) & " " & (item 2 of p as text) & " " & (item 1 of s as text) & " " & (item 2 of s as text)
  end tell
end tell' 2>/dev/null || echo "0 0 500 500")
EOF
CX=$(( POS_X + SIZ_W / 2 ))
CY=$(( POS_Y + SIZ_H / 2 ))
echo "    position=($POS_X,$POS_Y) size=${SIZ_W}x${SIZ_H}  center=($CX,$CY)"

echo ">>> 3. pushing EchoApp to background by activating Terminal"
osascript -e 'tell application "Terminal" to activate' 2>/dev/null || \
    osascript -e 'tell application "Finder" to activate'
sleep 0.4

CLICKER_FRONTMOST_BEFORE=$(osascript -e 'tell application "System Events" to name of first application process whose frontmost is true' 2>/dev/null || echo "?")
echo "    frontmost before clicks: $CLICKER_FRONTMOST_BEFORE"

echo ">>> 4. launching alma daemon"
export ALMA_CU_LOG_DLSYM=1
"$DAEMON" daemon --socket "$SOCK" --idle-seconds 60 2>/tmp/alma-cu-bgclick-daemon.log &
# Wait for the unix socket to appear (daemon creates it after AX-permission
# check and RunLoop setup, which can take ~1-2s on cold start).
for _ in 1 2 3 4 5 6 7 8 9 10; do
    [[ -S "$SOCK" ]] && break
    sleep 0.3
done
[[ -S "$SOCK" ]] || { echo "daemon never bound $SOCK"; cat /tmp/alma-cu-bgclick-daemon.log; exit 1; }

echo ">>> 5. sending 3 clicks via unix socket"
python3 - "$SOCK" "$ECHO_PID" "$CX" "$CY" <<'PY'
import socket, json, sys, time
sock, pid, cx, cy = sys.argv[1], int(sys.argv[2]), int(sys.argv[3]), int(sys.argv[4])
c = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM); c.connect(sock)
buf = b""
def rpc(cmd, args=None):
    global buf
    c.sendall((json.dumps({"id": cmd, "cmd": cmd, "args": args or {}}) + "\n").encode())
    while b"\n" not in buf: buf += c.recv(65536)
    line, buf = buf.split(b"\n", 1)
    return json.loads(line)
for i in range(3):
    r = rpc("click", {"x": cx, "y": cy, "pid": pid, "show_cursor": False})
    ok = r.get("ok", False)
    print(f"    click {i+1}: ok={ok} data={r.get('data')}")
    time.sleep(0.25)
PY

sleep 0.6

CLICKER_FRONTMOST_AFTER=$(osascript -e 'tell application "System Events" to name of first application process whose frontmost is true' 2>/dev/null || echo "?")
echo ">>> 6. checking pass criteria"
echo "    frontmost after clicks: $CLICKER_FRONTMOST_AFTER"

TAPS=$(grep -c '\[ECHO\] tap count=' "$ECHO_LOG" || echo 0)
BECOME_KEY=$(grep -c NSWindowDidBecomeKey "$ECHO_LOG" || echo 0)
BECOME_ACTIVE=$(grep -c NSApplicationDidBecomeActive "$ECHO_LOG" || echo 0)

echo "    taps recorded:                 $TAPS      (expect 3)"
echo "    NSWindowDidBecomeKey fired:    $BECOME_KEY"
echo "    NSApplicationDidBecomeActive:  $BECOME_ACTIVE (expect 0 — would be pass #4 fail)"
echo
echo "--- [ECHO] log ---"
grep '\[ECHO\]' "$ECHO_LOG" | head -30
echo "------------------"
echo "--- daemon log (last 20) ---"
tail -20 /tmp/alma-cu-bgclick-daemon.log || true
