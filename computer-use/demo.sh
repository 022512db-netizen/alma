#!/bin/bash
# Quick visual demo: open Calculator and click a sequence of buttons so you
# can watch the virtual cursor move around.
set -e

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
BIN="$SCRIPT_DIR/Alma Computer Use.app/Contents/MacOS/AlmaComputerUse"
SOCK="/tmp/alma-cu-demo.sock"

cleanup() {
    kill %1 2>/dev/null || true
    wait 2>/dev/null || true
    rm -f "$SOCK"
}
trap cleanup EXIT

if [[ ! -x "$BIN" ]]; then
    echo "Helper not built. Run: bash $SCRIPT_DIR/build.sh"
    exit 1
fi

rm -f "$SOCK"
"$BIN" daemon --socket "$SOCK" --idle-seconds 60 2>/dev/null &
sleep 0.5

osascript -e 'tell application "Calculator" to activate' >/dev/null
sleep 0.7

python3 - "$SOCK" <<'PY'
import socket, json, sys, time
c = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM); c.connect(sys.argv[1])
buf = b""
def rpc(cmd, args=None):
    global buf
    c.sendall((json.dumps({"id": cmd, "cmd": cmd, "args": args or {}}) + "\n").encode())
    while b"\n" not in buf: buf += c.recv(65536)
    line, buf = buf.split(b"\n", 1)
    return json.loads(line)

# Warm-up snap (triggers AXEnhancedUI), then live snap.
rpc("snap", {"bundle": "com.apple.calculator", "depth": 8})
snap = rpc("snap", {"bundle": "com.apple.calculator", "depth": 8})
by_name = {}
for e in snap["data"]["elements"]:
    n = e.get("title") or e.get("description")
    if n and n not in by_name: by_name[n] = e["ref"]

sequence = ["All Clear", "7", "Multiply", "9", "Equals"]
for name in sequence:
    ref = by_name.get(name)
    if not ref:
        print(f"(button '{name}' not found — skipping)")
        continue
    print(f"→ clicking {name} ({ref})")
    rpc("click", {"ref": ref})
    time.sleep(0.6)

print("\nDemo done. The calculator should show 63 (7×9).")
PY
