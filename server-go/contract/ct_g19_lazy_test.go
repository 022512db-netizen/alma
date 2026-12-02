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
// still runs in Node's prepareTurn) and completes. Without
// ALMA_GO_TURN_BEGIN=1 the /ws/threads client starts Node (Node's hub
// registers it); with it (G7 part 6, threads/localhub.go) Go's hub serves
// the socket alone — the snapshot, Go's broadcasts, a stop with no
// generation — and the send is the first wake. It needs a server no other test has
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
	hub := os.Getenv("ALMA_GO_TURN_BEGIN") == "1" && os.Getenv("ALMA_NODE_GEN_TURN_BEGIN") != "1"
	firstWake := "[GoLazy] wake ws /ws/threads"
	if hub {
		firstWake = "[GoLazy] wake ws /ws/threads generate_response"
		snap := ws.waitFor(0, 10*time.Second, "generating_snapshot", isType("generating_snapshot"))
		if ids, ok := dig(snap, "data", "ids").([]any); !ok || len(ids) != 0 {
			t.Fatalf("snapshot %v", snap)
		}
		if c, ok := dig(snap, "data", "compacting").([]any); !ok || len(c) != 0 {
			t.Fatalf("snapshot %v", snap)
		}
		// A Go write's broadcast reaches the socket from Go.
		m := ws.mark()
		th2 := ctThread(t, c, map[string]any{"model": model})
		ws.waitFor(m, 10*time.Second, "thread_created", func(e map[string]any) bool {
			return e["type"] == "thread_created" && dig(e, "data", "id") == th2["id"]
		})
		// A frame Node ignores, then a stop with no generation: the reset.
		ws.send(map[string]any{"type": "ct_g19_unknown"})
		m = ws.mark()
		ws.send(map[string]any{"type": "stop_generation", "data": map[string]any{"threadId": tid}})
		reset := ws.waitFor(m, 10*time.Second, "reset", func(e map[string]any) bool {
			return e["type"] == "thread_generating" && dig(e, "data", "id") == tid
		})
		if dig(reset, "data", "isGenerating") != false || dig(reset, "data", "reason") != "reset" {
			t.Fatalf("stop with no generation: %v", reset)
		}
		time.Sleep(500 * time.Millisecond)
		noNode("thread socket: snapshot, broadcast, stop")
	}
	var mark int
	if hub && os.Getenv("ALMA_GO_IDLE_TURN") == "1" {
		// The idle driver runs a plain send without Node (G7d step 7):
		// noTools is one it hands to Node, so the wake is still seen.
		mark = ws.mark()
		ws.send(map[string]any{"type": "generate_response", "data": map[string]any{
			"threadId": tid, "model": model, "enabledMCPServerIds": []string{}, "noTools": true,
			"userMessage": map[string]any{"role": "user", "parts": []any{map[string]any{"type": "text", "text": "ct-g19-lazy turn"}}},
		}})
	} else {
		mark = generate(t, ws, tid, model, "ct-g19-lazy turn")
	}
	evs := turnEvents(t, ws, mark, tid)
	if indexOf(evs, 0, isType("generation_completed")) < 0 {
		t.Fatalf("turn after the wake did not complete; types %v", evTypes(evs))
	}
	if hub {
		// The handover: Node's snapshot for the socket Go opened is not sent.
		n := 0
		for _, e := range ws.since(0) {
			if e["type"] == "generating_snapshot" {
				n++
			}
		}
		if n != 1 {
			t.Fatalf("%d generating_snapshot frames on the socket Go handed over", n)
		}
	}
	l := serverLog()
	if !strings.Contains(l, firstWake) {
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
