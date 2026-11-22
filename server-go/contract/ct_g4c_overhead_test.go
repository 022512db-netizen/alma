//go:build contract

package contract

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf16"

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
//
// The system prompt is the host's (macOS adds its AppleScript and calendar
// sections; the workspace path and the thread id vary in length), so the
// golden holds the overhead and the gauge less the system prompt's own
// estimate, taken from the request the model received: the tool definitions
// and the rows, the same on every machine.

// g4cEstimate is estimateTokensFromText.
func g4cEstimate(s string) int {
	cjk, units := 0, 0
	for _, r := range s {
		if r >= 0x4e00 && r <= 0x9fff || r >= 0x3400 && r <= 0x4dbf || r >= 0x3040 && r <= 0x309f || r >= 0x30a0 && r <= 0x30ff || r >= 0xac00 && r <= 0xd7af {
			cjk++
		}
		units += utf16.RuneLen(r)
	}
	return (cjk+1)/2 + (units-cjk+3)/4
}

func g4cCompactInGo() bool {
	return b24Turns() && os.Getenv("ALMA_NODE_GEN_COMPACT") != "1" && os.Getenv("ALMA_NODE_GEN_OWNER") != "1" &&
		os.Getenv("ALMA_NODE_GEN_REGISTRY") != "1"
}

func TestCtTurnOverheadG4c(t *testing.T) {
	db := ctDB(t)
	c := newClient(t)
	ctActivityOff(t, c)
	llm := ctLLM(t)
	_, model := ctProvider(t, c, llm, "custom")
	ws := wsDial(t, "/ws/threads")
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	from := b25LogLen(t)

	text := uniq("ct-g4c-overhead")
	load := mockllm.ToolCall{ID: "call_ct_g4c_load", Name: "Write", Args: `{}`}
	llm.On(func(rq *mockllm.Request) bool { return rq.Stream && rq.HasToolResult(load.ID) }, mockllm.Reply{Text: "ct-g4c loaded"})
	var mu sync.Mutex
	system := -1 // the first step's system prompt estimate
	llm.Once(func(rq *mockllm.Request) bool {
		if !rq.Stream || !strings.Contains(rq.LastUserText(), text) || rq.HasToolResult(load.ID) {
			return false
		}
		msgs, _ := rq.JSON["messages"].([]any)
		for _, m := range msgs {
			if m, _ := m.(map[string]any); m["role"] == "system" {
				if s, ok := m["content"].(string); ok {
					mu.Lock()
					system = g4cEstimate(s)
					mu.Unlock()
				}
				break
			}
		}
		return true
	}, mockllm.Reply{ToolCalls: []mockllm.ToolCall{load}})
	mark := generate(t, ws, tid, model, text)
	ws.waitFor(mark, 30*time.Second, "generation_completed", func(m map[string]any) bool {
		return m["type"] == "generation_completed" && dig(m, "data", "threadId") == tid
	})
	tfIdle(t, c, tid)

	mu.Lock()
	sys := system
	mu.Unlock()
	if sys < 0 {
		t.Fatal("the first step sent no system prompt")
	}
	var lines []string
	var stored string
	var overhead, ratio sql.NullFloat64
	if err := db.QueryRow(`SELECT COALESCE(json_type(metadata, '$.fixedOverheadTokens'), 'null'), json_extract(metadata, '$.fixedOverheadTokens'), json_extract(metadata, '$.wireTokenRatio') FROM chat_threads WHERE id = ?`, tid).Scan(&stored, &overhead, &ratio); err != nil {
		t.Fatal(err)
	}
	lines = append(lines, "stored fixedOverheadTokens "+stored)
	if overhead.Valid {
		lines = append(lines, fmt.Sprintf("stored fixedOverheadTokens - system prompt %v", overhead.Float64-float64(sys)))
	}
	// A measured wire ratio would scale the system prompt too.
	lines = append(lines, fmt.Sprintf("stored wireTokenRatio %v", ratio.Valid))
	// The gauge without usage: rows + Node's remembered overhead, scaled.
	ctExec(t, db, `UPDATE chat_messages SET metadata = json_remove(metadata, '$.usage') WHERE thread_id = ? AND json_valid(metadata)`, tid)
	body := c.get("/api/threads/" + esc(tid) + "/context-usage?model=" + esc(model)).Want(200).Body
	var g struct {
		ThreadID      string  `json:"threadId"`
		UsagePercent  float64 `json:"usagePercent"`
		TotalTokens   float64 `json:"totalTokens"`
		ContextWindow float64 `json:"contextWindow"`
	}
	if err := json.Unmarshal(body, &g); err != nil {
		t.Fatalf("gauge %s: %v", body, err)
	}
	if g.ThreadID != tid {
		t.Errorf("gauge threadId %q, want %q", g.ThreadID, tid)
	}
	if want := math.Round(g.TotalTokens/g.ContextWindow*1000) / 10; g.UsagePercent != want {
		t.Errorf("gauge usagePercent %v, want %v (%v of %v)", g.UsagePercent, want, g.TotalTokens, g.ContextWindow)
	}
	lines = append(lines, fmt.Sprintf("gauge totalTokens - system prompt %v contextWindow %v", g.TotalTokens-float64(sys), g.ContextWindow))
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
