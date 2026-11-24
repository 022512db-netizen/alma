//go:build contract

package contract

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// TestCtG21FeishuLazy is G21a's acceptance: on a fresh lazy server
// (ALMA_GO_LAZY_NODE=1 ALMA_CT_LAZY_FRESH=1 ALMA_GO_TURN_BEGIN=1, go mode,
// run alone) an enabled Feishu bot starts, connects its /ws/threads and
// consumes lark-cli's event bus (the fake) with Node down. Its DM's turn is
// a generate_response, which still starts Node (G7: the turn itself is not
// Go's alone yet), so the first and only wake must be that one; with
// ALMA_CT_G21_NO_TURN_WAKE=1 (once G7 lands) the whole turn must not wake.
func TestCtG21FeishuLazy(t *testing.T) {
	logPath := os.Getenv("ALMA_CT_SERVER_LOG")
	if os.Getenv("ALMA_CT_SERVER") != "go" || os.Getenv("ALMA_GO_LAZY_NODE") != "1" || os.Getenv("ALMA_CT_LAZY_FRESH") != "1" || logPath == "" {
		t.Skip("lazy Node: go mode with ALMA_GO_LAZY_NODE=1 ALMA_CT_LAZY_FRESH=1, on a fresh server, only")
	}
	for _, e := range []string{"ALMA_NODE_FEISHU", "ALMA_NODE_CHANNEL_FEISHU", "ALMA_NODE_GEN_OWNER", "ALMA_NODE_GEN_REGISTRY", "ALMA_NODE_FS_THREADS", "ALMA_NODE_FS_LOG", "ALMA_NODE_FS_LEDGER", "ALMA_NODE_FS_SEND", "ALMA_NODE_FS_INPUT", "ALMA_NODE_FS_EVENTS"} {
		if os.Getenv(e) == "1" {
			t.Skipf("%s keeps the bot in Node", e)
		}
	}
	noNode := func(when string) { t.Helper(); g21NoNode(t, logPath, when) }
	noNode("boot")
	if os.Getenv("ALMA_GO_TURN_BEGIN") != "1" {
		t.Skip("the bot's /ws/threads is Go's while idle only with ALMA_GO_TURN_BEGIN=1")
	}

	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	llm.On(func(r *mockllm.Request) bool { return strings.Contains(string(r.Body), "single emoji reaction") }, mockllm.Reply{Text: "none"})
	llm.On(mockllm.MatchUserText("ctg21-lazy"), mockllm.Reply{Text: "Lazy answer from Go."})

	script, err := os.ReadFile(filepath.Join("..", "internal", "feishu", "testdata", "lark-cli"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(script)
	for _, r := range [][2]string{
		{`"event consume") exec sleep 120 ;;`, `"event consume") touch "$D/events"; exec tail -n 0 -f "$D/events" ;;
"api DELETE") echo '{"code":0,"data":{}}' ;;`},
		{`echo "$(pwd)|$*" >> "$D/log"`, `printf '%s|%s\n' "$(pwd)" "$*" >> "$D/log"`},
	} {
		if !strings.Contains(s, r[0]) {
			t.Fatalf("fake lark-cli: no %q to patch", r[0])
		}
		s = strings.Replace(s, r[0], r[1], 1)
	}
	ghbin := filepath.Join(b33Sandbox(t), "ghbin")
	b33WriteExec(t, filepath.Join(ghbin, "lark-cli"), s)
	state := filepath.Join(ghbin, "state")
	os.RemoveAll(state)
	if err := os.MkdirAll(state, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(state) })
	os.WriteFile(filepath.Join(state, "profiles"), []byte(`[{"name":"alma-feishu","brand":"feishu","appId":"cli_feishu","active":true}]`), 0o644)
	log := func() string {
		b, _ := os.ReadFile(filepath.Join(state, "log"))
		return string(b)
	}

	ctPatchSettingsUndo(t, c, map[string]any{"feishu": map[string]any{"enabled": true, "defaultModel": model}})
	deadline := time.Now().Add(30 * time.Second)
	for !strings.Contains(log(), "event consume") {
		if time.Now().After(deadline) {
			t.Fatalf("no event consumer:\n%s", log())
		}
		time.Sleep(100 * time.Millisecond)
	}
	time.Sleep(1500 * time.Millisecond) // the bot's socket, its bot info, its health check
	noNode("bot start")
	ev, _ := json.Marshal(map[string]any{
		"event_id": "ev_g21_lazy", "message_id": "om_g21in", "chat_id": "oc_g21dm", "chat_type": "p2p",
		"message_type": "text", "content": `{"text":"hello ctg21-lazy"}`, "sender_id": "ou_g21", "timestamp": "1",
	})
	f, err := os.OpenFile(filepath.Join(state, "events"), os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	f.Write(append(ev, '\n'))
	f.Close()
	deadline = time.Now().Add(60 * time.Second)
	for !strings.Contains(log(), `Lazy answer from Go.`) {
		if time.Now().After(deadline) {
			t.Fatalf("no reply sent:\n%s", log())
		}
		time.Sleep(50 * time.Millisecond)
	}
	time.Sleep(2 * time.Second) // the turn's tail: reactions, the chat log, the ledger
	c.get("/api/feishu/status").Want(200)
	c.put("/api/settings", map[string]any{"feishu": map[string]any{"enabled": false}}).Want(200)
	time.Sleep(1 * time.Second)
	if os.Getenv("ALMA_CT_G21_NO_TURN_WAKE") == "1" {
		noNode("a Feishu turn")
		t.Logf("lazy: a Feishu bot turn ran with Node never started")
		return
	}
	b, _ := os.ReadFile(logPath)
	l := string(b)
	n := strings.Count(l, "[GoLazy] wake")
	i := strings.Index(l, "[GoLazy] wake")
	if i < 0 || !strings.HasPrefix(l[i:], "[GoLazy] wake ws /ws/threads generate_response") {
		t.Fatalf("the first wake is not the turn's generate_response: %.300s", l[max(i, 0):])
	}
	t.Logf("lazy: %d Node wake(s), the first the turn's generate_response", n)
}

// g21NoNode fails when the lazy server's log shows Node started.
func g21NoNode(t *testing.T, logPath, when string) {
	t.Helper()
	b, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	l := string(b)
	if !strings.Contains(l, "[GoLazy] Node not started") {
		t.Fatalf("lazy boot did not leave Node down")
	}
	for _, k := range []string{"[GoLazy] wake", "Node server started"} {
		if i := strings.Index(l, k); i >= 0 {
			t.Fatalf("%s: Node started: %.300s", when, l[i:])
		}
	}
}

// TestCtG21WorkspacesLazy: on a fresh lazy server (run alone) GET
// /api/workspaces creates the default workspace in Go instead of starting
// Node for it, and the second call lists it as the default.
func TestCtG21WorkspacesLazy(t *testing.T) {
	logPath := os.Getenv("ALMA_CT_SERVER_LOG")
	if os.Getenv("ALMA_CT_SERVER") != "go" || os.Getenv("ALMA_GO_LAZY_NODE") != "1" || os.Getenv("ALMA_CT_LAZY_FRESH") != "1" || logPath == "" {
		t.Skip("lazy Node: go mode with ALMA_GO_LAZY_NODE=1 ALMA_CT_LAZY_FRESH=1, on a fresh server, only")
	}
	for _, e := range []string{"ALMA_NODE_GEN_DEFAULT_WS", "ALMA_NODE_GEN_OWNER", "ALMA_NODE_GEN_REGISTRY"} {
		if os.Getenv(e) == "1" {
			t.Skipf("%s leaves the default workspace to Node", e)
		}
	}
	g21NoNode(t, logPath, "boot")
	c := newClient(t)
	// getAllWorkspaces runs before getOrCreateDefaultWorkspace: the first
	// list of a fresh database does not hold the row it creates.
	first := c.get("/api/workspaces").Want(200).Arr()
	second := c.get("/api/workspaces").Want(200).Arr()
	defaults := 0
	for _, v := range second {
		w, _ := v.(map[string]any)
		if w["isDefault"] == true {
			defaults++
			if w["name"] != "Default" || w["isTemporary"] != false || w["showInList"] != true {
				t.Errorf("default row: %v", w)
			}
		}
	}
	if defaults != 1 || len(second) != len(first)+1 {
		t.Fatalf("first %d rows, second %d with %d default(s)", len(first), len(second), defaults)
	}
	time.Sleep(500 * time.Millisecond)
	g21NoNode(t, logPath, "GET /api/workspaces")
	t.Logf("lazy: the default workspace was made with Node never started")
}
