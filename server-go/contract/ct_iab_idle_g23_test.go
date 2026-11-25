//go:build contract

package contract

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// TestCtIabHostIdleG23: the native app's /ws/iab-host at launch. The
// welcome is byte-for-byte Node's (the golden holds the hash of Node's
// frame), the host's targets reach Go's routes and the phone relay; FRESH
// none of that starts Node. A request only Node answers (a body Go hands
// back) then wakes it, and Node, through the bridge Go dials once it is
// up, knows the host and its tabs (it maps the thread to the workspace of
// the host's tab).
//
//	ALMA_GO_LAZY_NODE=1 ALMA_CT_LAZY_FRESH=1 ALMA_GO_TURN_BEGIN=1 CT_RUN='^TestCtIabHostIdleG23$' sh server-go/scripts/contract.sh go
func TestCtIabHostIdleG23(t *testing.T) {
	// route: WS /ws/iab-host
	// route: WS /ws/iab/:rest
	// route: GET /api/iab/host
	// route: POST /api/iab/click
	c := newClient(t)
	fresh := os.Getenv("ALMA_GO_LAZY_NODE") == "1" && os.Getenv("ALMA_CT_LAZY_FRESH") == "1" && os.Getenv("ALMA_GO_TURN_BEGIN") == "1"
	logPath := os.Getenv("ALMA_CT_SERVER_LOG")
	iabNoHost(t, c)
	var lines []string

	// The welcome as the app reads it.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	raw, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(ctBase, "http")+"/ws/iab-host", nil)
	if err != nil {
		t.Fatal(err)
	}
	raw.SetReadLimit(-1)
	_, first, err := raw.Read(ctx)
	cancel()
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(first)
	lines = append(lines, fmt.Sprintf("welcome: %d bytes sha256 %s", len(first), hex.EncodeToString(sum[:])))
	raw.Close(websocket.StatusNormalClosure, "")
	iabNoHost(t, c)

	wsID, threadID := iabWorkspaceThread(t, c)
	h := iabHost(t, c, nil, 0)
	h.p.send(map[string]any{"type": "hello", "targets": []any{map[string]any{"workspaceId": wsID, "id": "t1"}}})
	h.p.send(map[string]any{"type": "rtc_bridge", "m": map[string]any{"t": "ready", "codecs": []any{"h264"}}})
	eventually(t, 5*time.Second, "one target", func() bool {
		ts, _ := c.get("/api/iab/host").Want(200).Obj()["targets"].([]any)
		return len(ts) == 1
	})
	mapped := func(what string, r *ctResp) {
		o := r.Obj()
		body, _ := o["body"].(map[string]any)
		lines = append(lines, fmt.Sprintf("%s: %d op=%v workspace mapped=%v selector=%v", what, r.Status, o["op"], body["workspace"] == wsID, body["selector"]))
	}
	mapped("click", c.post("/api/iab/click", map[string]any{"thread": threadID, "selector": "#g"}))
	ph := peerDial(t, "/ws/iab/"+esc(threadID), nil)
	open := h.p.waitMsg(5*time.Second, "live_open", func(m map[string]any) bool { return m["type"] == "live_open" && m["threadId"] == threadID })
	lines = append(lines, fmt.Sprintf("phone: live_open workspace mapped=%v", open["workspaceId"] == wsID))
	ph.close()
	if fresh {
		g21NoNode(t, logPath, "the host socket, its routes and the phone relay")
	}

	// Content-Encoding: identity is Node's (express.json reads it, Go
	// hands it back): Node answers through the host it was handed.
	cn := newClient(t)
	cn.hdr.Set("Content-Encoding", "identity")
	mapped("click via Node", cn.post("/api/iab/click", map[string]any{"thread": threadID, "selector": "#n"}))
	reqs := h.requests("click")
	if len(reqs) < 2 {
		t.Fatalf("host requests: %v", reqs)
	}
	if fresh {
		b, _ := os.ReadFile(logPath)
		l := string(b)
		i := strings.Index(l, "[GoLazy] wake")
		if i < 0 {
			t.Fatal("Node did not wake for the request Go hands back")
		}
		t.Logf("%.120s", l[i:])
		if id := str(reqs[len(reqs)-1]["id"]); !strings.HasPrefix(id, "n") {
			t.Fatalf("Node's request id %q: not over the bridge", id)
		}
	}
	goldenCompare(t, "iab_idle_g23.golden", lines)
}
