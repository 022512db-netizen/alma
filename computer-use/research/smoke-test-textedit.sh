#!/bin/bash
# Smoke test #2: click a real Cocoa background app (TextEdit).
# We don't have the NSApp.isActive hook that EchoApp provides, so the
# criteria are observed externally:
#   1. The TextEdit document receives a character AT the click point
#      (we click in the text area, then type "x" via the daemon).
#   2. The clicker app stays frontmost.
#   3. TextEdit stays .activationPolicy=regular but is NOT frontmost.
set -euo pipefail
cd "$(dirname "$0")/.."

DAEMON="$PWD/Alma Computer Use.app/Contents/MacOS/AlmaComputerUse"
SOCK="/tmp/alma-cu-textedit-smoke.sock"

[[ -x "$DAEMON" ]] || { echo "Build alma first: bash build.sh"; exit 1; }

cleanup() {
    kill %1 2>/dev/null || true
    wait 2>/dev/null || true
    rm -f "$SOCK"
    osascript -e 'tell application "TextEdit" to quit saving no' 2>/dev/null || true
}
trap cleanup EXIT

rm -f "$SOCK"

echo ">>> 1. opening TextEdit with a fresh empty doc"
osascript <<'OSA' >/dev/null
tell application "TextEdit"
    activate
    set docTxt to ""
    if (count of documents) = 0 then
        make new document at front with properties {text:docTxt}
    else
        set text of document 1 to docTxt
    end if
end tell
OSA
sleep 1.0

TE_PID=$(pgrep -x TextEdit | head -1)
echo "    TextEdit pid=$TE_PID"

echo ">>> 2. window bounds"
read -r POS_X POS_Y SIZ_W SIZ_H <<EOF
$(osascript -e '
tell application "System Events"
  tell process "TextEdit"
    set p to position of window 1
    set s to size of window 1
    return (item 1 of p as text) & " " & (item 2 of p as text) & " " & (item 1 of s as text) & " " & (item 2 of s as text)
  end tell
end tell')
EOF
CX=$(( POS_X + SIZ_W / 2 ))
CY=$(( POS_Y + 100 ))  # inside the text area, above center
echo "    position=($POS_X,$POS_Y) size=${SIZ_W}x${SIZ_H}  click=($CX,$CY)"

echo ">>> 3. push TextEdit to background"
osascript -e 'tell application "Terminal" to activate' 2>/dev/null || \
    osascript -e 'tell application "Finder" to activate'
sleep 0.5
FRONT_BEFORE=$(osascript -e 'tell application "System Events" to name of first application process whose frontmost is true' 2>/dev/null || echo "?")
echo "    frontmost before clicks: $FRONT_BEFORE"

echo ">>> 4. launching alma daemon"
"$DAEMON" daemon --socket "$SOCK" --idle-seconds 60 2>/tmp/alma-cu-textedit-daemon.log &
for _ in 1 2 3 4 5 6 7 8 9 10; do
    [[ -S "$SOCK" ]] && break; sleep 0.3
done
[[ -S "$SOCK" ]] || { echo "daemon never bound $SOCK"; cat /tmp/alma-cu-textedit-daemon.log; exit 1; }

echo ">>> 5. click + type 'x' via daemon"
python3 - "$SOCK" "$TE_PID" "$CX" "$CY" <<'PY'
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
r = rpc("click", {"x": cx, "y": cy, "pid": pid, "show_cursor": False})
print(f"    click: ok={r.get('ok')} {r.get('data')}")
time.sleep(0.25)
# Daemon's type_text requires pid too. Note: keyboard path is NOT covered by
# bgclick-rev; it still routes via the stock pressKey/typeText. If TextEdit
# didn't become key, this typed char will go nowhere. That's the expected
# limitation — the click test is what we're measuring; typing is just a
# witness that the click hit the intended text region.
r = rpc("type_text", {"text": "x", "pid": pid})
print(f"    type:  ok={r.get('ok')} {r.get('data')}")
time.sleep(0.4)
PY

sleep 0.5
FRONT_AFTER=$(osascript -e 'tell application "System Events" to name of first application process whose frontmost is true' 2>/dev/null || echo "?")
echo ">>> 6. check"
echo "    frontmost after clicks: $FRONT_AFTER"

echo ">>> 7. read TextEdit doc text"
DOC_TEXT=$(osascript -e 'tell application "TextEdit" to return text of document 1' 2>/dev/null | tr -d '\n')
echo "    document contents: [$DOC_TEXT]"
if [[ "$DOC_TEXT" == *"x"* ]]; then
    echo "    ✓ char 'x' reached TextEdit — click delivered and key focus followed"
else
    echo "    ✗ char 'x' NOT in doc — click may not have focused the text area"
fi
echo "--- daemon log ---"
tail -10 /tmp/alma-cu-textedit-daemon.log || true
