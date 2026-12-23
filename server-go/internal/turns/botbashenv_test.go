package turns

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/nodebridge"
)

// A turn Node prepared runs its Bash in Go with Node's block, which names no
// bot: the command must still carry the bot and its token (Discord: zvc).
func TestNodePreparedTurnBashCarriesTheBot(t *testing.T) {
	if !bashNativeSupported {
		t.Skip("no native bash here")
	}
	dir := t.TempDir()
	run := func(native bool) (*llm, *fakeBridge) {
		l := &llm{script: []func(http.ResponseWriter, http.Flusher){
			sse(chunk(`{"role":"assistant","tool_calls":[{"index":0,"id":"call_b","type":"function","function":{"name":"Bash","arguments":"{\"command\":\"echo \\\"<$ALMA_BOT_ID:$ALMA_TURN_TOKEN:$ALMA_ROOM_ID>\\\"\",\"description\":\"d\"}"}}]}`, ""),
				chunk(`{}`, "tool_calls"), usageChunk),
			sse(chunk(`{"role":"assistant","content":"ok"}`, ""), chunk(`{}`, "stop"), usageChunk),
		}}
		b := newFakeBridge()
		b.setup = func(r *Runner) {
			r.Bridge = &fakeBash{fakeBridge: b}
			r.BotBashEnv = func(threadID string) map[string]string {
				return map[string]string{"ALMA_BOT_ID": "nova", "ALMA_TURN_TOKEN": "tok-" + threadID, "ALMA_ROOM_ID": "r1"}
			}
		}
		_, fin := startTurn(t, l, b, &fakeThreads{}, func(p map[string]any) {
			def := map[string]any{"name": "Bash", "description": "bash", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{"command": map[string]any{"type": "string"}}}}
			if native {
				def["native"] = map[string]any{"kind": "Bash", "safetyMode": "exact"}
				p["nativeTools"] = map[string]any{"root": dir, "timeoutMs": 60000, "longTimeoutMs": 60000, "maxTimeoutMs": 60000,
					"bash": map[string]any{"shell": "/bin/bash", "shellArgs": []string{"-c"}, "env": map[string]string{"PATH": os.Getenv("PATH"), "HOME": dir}, "scratchDir": dir}}
			}
			p["tools"] = []any{def}
		})
		if fin.Error != nil {
			t.Fatalf("finish %+v", fin.Error)
		}
		return l, b
	}
	l, _ := run(true)
	if len(l.bodies) != 2 || !strings.Contains(l.bodies[1], "nova:tok-t1:r1") {
		t.Fatalf("the command did not carry its bot: %v", l.bodies)
	}
	// Node runs it (stored secrets): the call carries it.
	_, b := run(false)
	if len(b.tools) != 1 || b.tools[0].BashEnv["ALMA_TURN_TOKEN"] != "tok-t1" || b.tools[0].BashEnv["ALMA_BOT_ID"] != "nova" {
		t.Fatalf("node calls %+v", b.tools)
	}
}

func TestAddBotBashEnv(t *testing.T) {
	calls := 0
	r := &Runner{BotBashEnv: func(string) map[string]string { calls++; return map[string]string{"ALMA_TURN_TOKEN": "new"} }}
	node := &nodebridge.TurnNativeBash{Env: map[string]string{"PATH": "/bin"}}
	nt := &nodebridge.TurnNativeTools{Root: "/w", Bash: node}
	p := &nodebridge.TurnPrepareResponse{ThreadID: "t1", NativeTools: nt}
	r.addBotBashEnv(p)
	if p.NativeTools.Bash.Env["ALMA_TURN_TOKEN"] != "new" || p.NativeTools.Bash.Env["PATH"] != "/bin" || p.NativeTools.Root != "/w" {
		t.Fatalf("block %+v", p.NativeTools.Bash)
	}
	if nt.Bash != node || len(node.Env) != 1 {
		t.Fatal("Node's own block was changed under a reader")
	}
	r.addBotBashEnv(p) // one Go composed, or a run already given one
	(&Runner{}).addBotBashEnv(p)
	r.addBotBashEnv(&nodebridge.TurnPrepareResponse{})
	if calls != 1 {
		t.Fatalf("%d tokens minted", calls)
	}
	if raw, _ := json.Marshal(nodebridge.TurnToolRequest{}); strings.Contains(string(raw), "bashEnv") {
		t.Fatalf("empty bashEnv sent: %s", raw)
	}
}
