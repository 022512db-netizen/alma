//go:build contract

package contract

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// G19 lazy Node: with ALMA_GO_LAZY_NODE=1 and no plugin, a fresh launch
// serves a provider, a thread, its reads and a settings write with no Node
// process started; the chat turn then starts Node on demand (generate_response
// still runs in Node's prepareTurn, and Node's hub registers /ws/threads
// clients: G7 step 4) and completes. It needs a server no other test has
// used, so it runs only when asked for, alone:
//
//	ALMA_GO_LAZY_NODE=1 ALMA_CT_LAZY_FRESH=1 CT_RUN='^TestCtG19LazyNoNode$' sh server-go/scripts/contract.sh go
//
// Once a turn needs no Node, the expected first wake below moves on (or
// goes away) with it.
func TestCtG19LazyNoNode(t *testing.T) {
	logPath := os.Getenv("ALMA_CT_SERVER_LOG")
	if os.Getenv("ALMA_CT_SERVER") != "go" || os.Getenv("ALMA_GO_LAZY_NODE") != "1" || os.Getenv("ALMA_CT_LAZY_FRESH") != "1" || logPath == "" {
		t.Skip("lazy Node: go mode with ALMA_GO_LAZY_NODE=1 ALMA_CT_LAZY_FRESH=1, on a fresh server, only")
	}
	serverLog := func() string {
		b, err := os.ReadFile(logPath)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	noNode := func(when string) {
		t.Helper()
		l := serverLog()
		if strings.Contains(l, "Node server started") || strings.Contains(l, "[GoLazy] wake") {
			i := strings.Index(l, "[GoLazy] wake")
			if i < 0 {
				i = strings.Index(l, "Node server started")
			}
			t.Fatalf("%s: Node started: %.300s", when, l[i:])
		}
	}
	if l := serverLog(); !strings.Contains(l, "[GoLazy] Node not started") {
		t.Fatalf("lazy boot did not leave Node down; log: %.2000s", l)
	}
	noNode("boot")

	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	th := ctThread(t, c, map[string]any{"model": model})
	tid := str(th["id"])
	c.get("/api/threads").Want(200)
	c.get("/api/threads/" + esc(tid)).Want(200)
	c.get("/api/settings").Want(200)
	ctPatchSettings(t, c, map[string]any{"chat": map[string]any{"defaultModel": model}})
	c.get("/api/providers").Want(200)
	c.get("/api/models").Want(200)
	time.Sleep(500 * time.Millisecond) // a late bridge notification would land by now
	noNode("thread + settings")

	// G19b: what a Node started now would answer, given by Go while idle
	// (ALMA_NODE_GEN_LAZY_<GROUP>=1 sends each back to Node).
	if o := c.get("/api/activity-recorder/status").Want(200).Obj(); o["running"] != false || o["config"] != nil {
		t.Fatalf("activity status %v", o)
	}
	if o := c.get("/api/mobile-relay/status").Want(200).Obj(); o["state"] != "stopped" {
		t.Fatalf("mobile relay status %v", o)
	}
	if o := c.get("/api/pip/state").Want(200).Obj(); o["open"] != false {
		t.Fatalf("pip state %v", o)
	}
	c.post("/api/pip/hide", map[string]any{}).Want(200)
	c.post("/api/pip/invalidate", map[string]any{"threadId": tid}).Want(200)
	c.post("/api/pip/invalidate", map[string]any{}).Want(400)
	c.put("/api/herdr/mutes", map[string]any{"workspace": "g19b-w", "muted": true}).Want(200)
	c.put("/api/herdr/mutes", map[string]any{"workspace": "g19b-w", "muted": false}).Want(200)
	pins := c.get("/api/herdr/pins").Want(200).Obj()
	c.put("/api/herdr/pins", map[string]any{"tabs": pins["tabs"]}).Want(200)
	time.Sleep(500 * time.Millisecond)
	noNode("activity, relay, pip, herdr")

	const reply = "Lazy Node woke for this"
	llm.On(mockllm.MatchUserText("ct-g19-lazy"), mockllm.Reply{Text: reply})
	ws := wsDial(t, "/ws/threads")
	mark := generate(t, ws, tid, model, "ct-g19-lazy turn")
	evs := turnEvents(t, ws, mark, tid)
	if indexOf(evs, 0, isType("generation_completed")) < 0 {
		t.Fatalf("turn after the wake did not complete; types %v", evTypes(evs))
	}
	l := serverLog()
	if !strings.Contains(l, "[GoLazy] wake ws /ws/threads") {
		i := strings.Index(l, "[GoLazy] wake")
		if i < 0 {
			t.Fatal("the turn completed but no wake was logged")
		}
		t.Fatalf("first wake is not the thread socket: %.200s", l[i:])
	}
	if !strings.Contains(l, "Node server started") {
		t.Fatal("woken, but no Node server started")
	}
}
