//go:build contract

package contract

import (
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// G4c: the fixed overhead a step remembers is Go's. A turn whose model
// calls Write directly widens the active tools (ToolSearch), so step 1's
// overhead moved: prepareStepCompaction's rememberFixedOverhead. Node ran it
// through a quiet POST /turn/compact; Go now writes the thread's metadata
// and pushes overhead_remembered to Node's table. The gauge's estimate-only
// fallback (usage stripped from the rows) reads that table, so its total
// must be the same in node, go and go-proxy mode and with
// ALMA_NODE_GEN_COMPACT=1 (golden turn-overhead-g4c.golden.txt, recorded in
// node mode). The server log proves who remembered it.

func g4cCompactInGo() bool {
	return b24Turns() && os.Getenv("ALMA_NODE_GEN_COMPACT") != "1" && os.Getenv("ALMA_NODE_GEN_OWNER") != "1" &&
		os.Getenv("ALMA_NODE_GEN_REGISTRY") != "1"
}

func TestCtTurnOverheadG4c(t *testing.T) {
	db := ctDB(t)
	c := newClient(t)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	ws := wsDial(t, "/ws/threads")
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	from := b25LogLen(t)

	text := uniq("ct-g4c-overhead")
	load := mockllm.ToolCall{ID: "call_ct_g4c_load", Name: "Write", Args: `{}`}
	llm.On(func(rq *mockllm.Request) bool { return rq.Stream && rq.HasToolResult(load.ID) }, mockllm.Reply{Text: "ct-g4c loaded"})
	llm.Once(func(rq *mockllm.Request) bool {
		return rq.Stream && strings.Contains(rq.LastUserText(), text) && !rq.HasToolResult(load.ID)
	}, mockllm.Reply{ToolCalls: []mockllm.ToolCall{load}})
	mark := generate(t, ws, tid, model, text)
	ws.waitFor(mark, 30*time.Second, "generation_completed", func(m map[string]any) bool {
		return m["type"] == "generation_completed" && dig(m, "data", "threadId") == tid
	})
	tfIdle(t, c, tid)

	var lines []string
	var stored string
	if err := db.QueryRow(`SELECT COALESCE(json_type(metadata, '$.fixedOverheadTokens'), 'null') FROM chat_threads WHERE id = ?`, tid).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	lines = append(lines, "stored fixedOverheadTokens "+stored)
	// The gauge without usage: rows + Node's remembered overhead, scaled.
	ctExec(t, db, `UPDATE chat_messages SET metadata = json_remove(metadata, '$.usage') WHERE thread_id = ? AND json_valid(metadata)`, tid)
	body := string(c.get("/api/threads/" + esc(tid) + "/context-usage?model=" + esc(model)).Want(200).Body)
	lines = append(lines, "gauge "+regexp.MustCompile(`"threadId":"[^"]*"`).ReplaceAllString(body, `"threadId":"<tid>"`))
	goldenCompare(t, "turn-overhead-g4c.golden.txt", lines)

	if !b24HasLog(t) {
		return
	}
	if g4cCompactInGo() {
		b27Lines(t, from, 1, "[AutoCompact:prepareStep] thread "+tid+": fixed overhead ", "remembered in Go")
		if n := b27Count(t, from, "call POST /__alma_go/turn/compact"); n != 0 {
			t.Errorf("%d /turn/compact call(s) with the overhead in Go", n)
		}
	}
}
