//go:build contract

package contract

import (
	"database/sql"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// G4a (PLAN.md): a Go turn's trace work is Go's own. Four turns on one
// anthropic thread whose model id is this test's alone (the context-window
// ledger is keyed by model id, process-wide):
//
//   - "one" thinks: its op row and steps are written, and its signature is
//     bound to the turn's system prompt (Go's ledger in go mode);
//   - "two" replays that thinking (same prompt: still bound);
//   - "quick" comes from QuickChat (another prompt: the block is stale and
//     dropped, which only the ledger knows);
//   - "three" is refused with a context-window error naming its size: the
//     op row carries the error, and the model's window (what the thread's
//     context gauge reads) is clamped below the size from then on.
//
// The golden is recorded in node mode:
//
//	CT_UPDATE_GOLDEN=1 CT_RUN='TestCtTurnTraceG4a$' sh server-go/scripts/contract.sh node
//
// In go mode with G4a on (no ALMA_NODE_GEN_TRACE/_OWNER/_REGISTRY) and the
// bridge trace on (ALMA_GO_BRIDGE_TRACE=1), no turn/trace call reaches Node.
func g4aTraceInGo() bool {
	return b24Turns() && os.Getenv("ALMA_NODE_GEN_TRACE") != "1" && os.Getenv("ALMA_NODE_GEN_OWNER") != "1" &&
		os.Getenv("ALMA_NODE_GEN_REGISTRY") != "1" && os.Getenv("ALMA_NODE_TURN_TRACE") != "1" &&
		os.Getenv("ALMA_NODE_TURN_ERROR_TRACE") != "1"
}

func TestCtTurnTraceG4a(t *testing.T) {
	c := newClient(t)
	db := ctDB(t)
	llm := ctLLM(t)
	tag := uniq("ct-g4a")
	modelID := uniq("mock-g4a")
	pid := uniq("ct-g4a-anthropic")
	c.post("/api/providers", map[string]any{
		"id": pid, "name": "CT G4a", "type": "anthropic", "apiKey": "ct-key", "baseURL": llm.URL + "/v1",
		"enabled": true, "models": []string{modelID},
	}).Want(201)
	t.Cleanup(func() { c.del("/api/providers/" + esc(pid)) })
	c.put("/api/providers/"+esc(pid)+"/models", map[string]any{"models": []string{modelID},
		"availableModels": []any{map[string]any{"id": modelID, "capabilityOverrides": map[string]any{"functionCalling": true}}}}).Want(200)
	model := pid + ":" + modelID

	llm.On(mockllm.MatchUserText("one "+tag), mockllm.Reply{Reasoning: "pondering " + tag, Text: "first " + tag})
	llm.On(mockllm.MatchUserText("two "+tag), mockllm.Reply{Text: "second " + tag})
	llm.On(mockllm.MatchUserText("quick "+tag), mockllm.Reply{Text: "quick reply " + tag})
	llm.Once(mockllm.MatchUserText("three "+tag), mockllm.Reply{Status: 400, ErrorMessage: "prompt is too long: 50000 tokens > 40000 maximum"})
	llm.On(mockllm.MatchUserText("three "+tag), mockllm.Reply{Text: "third " + tag})

	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	from := b25LogLen(t)
	ws := wsDial(t, "/ws/threads")
	sig := regexp.MustCompile(`sig_mock_\d+`)
	ids := map[string]string{}
	idOf := func(s string) string {
		if s == "" {
			return ""
		}
		if v, ok := ids[s]; ok {
			return v
		}
		ids[s] = fmt.Sprintf("ID%d", len(ids)+1)
		return ids[s]
	}
	norm := func(s string) string {
		return strings.NewReplacer(tag, "<tag>", modelID, "MODEL", pid, "PID", tid, "TID").Replace(s)
	}
	var lines []string
	window := func(name string) {
		r := c.get("/api/threads/" + esc(tid) + "/context-usage?model=" + esc(model)).Want(200)
		lines = append(lines, name+" contextWindow="+jsonStr(r.Obj()["contextWindow"]))
	}
	ns := func(v sql.NullString) string {
		if !v.Valid {
			return "null"
		}
		return norm(v.String)
	}

	window("before")
	for _, text := range []string{"one", "two", "quick", "three"} {
		mark := tfSend(ws, "generate_response", map[string]any{
			"threadId": tid, "model": model, "enabledMCPServerIds": []any{}, "tools": []any{},
			"userMessage": tfUser(text + " " + tag),
			// QuickChat builds another system prompt: the thinking bound to
			// the first one is stale, and the ledger drops it.
			"fromQuickChat": text == "quick",
		})
		evs := turnEvents(t, ws, mark, tid)
		end := "none"
		for _, e := range evs {
			switch e["type"] {
			case "generation_completed", "generation_stopped":
				end = str(e["type"])
			case "generation_error":
				end = "generation_error " + firstLine(norm(str(dig(e, "data", "error"))))
			}
		}
		eventually(t, 20*time.Second, text+": thread idle", func() bool {
			return dig(c.get("/api/threads/"+esc(tid)).Want(200).Obj(), "isGenerating") != true
		})
		var thinking []string
		for _, r := range llm.RequestsOf(mockllm.KindAnthropic) {
			if !r.IsGeneration() || !strings.Contains(r.LastUserText(), text+" "+tag) {
				continue
			}
			msgs, _ := r.JSON["messages"].([]any)
			for _, m := range msgs {
				parts, _ := dig(m, "content").([]any)
				for _, p := range parts {
					if dig(p, "type") == "thinking" {
						thinking = append(thinking, norm(str(dig(p, "thinking")))+"/"+sig.ReplaceAllString(str(dig(p, "signature")), "sig_mock_N"))
					}
				}
			}
			break
		}
		lines = append(lines, fmt.Sprintf("turn %s: %s thinking=%q", text, end, thinking))
		window("after " + text)
	}

	var rows []string
	for _, m := range c.get("/api/threads/" + esc(tid) + "/messages").Want(200).Arr() {
		rows = append(rows, str(dig(m, "message", "role"))+":"+norm(assistantText(m)))
	}
	lines = append(lines, "rows: "+strings.Join(rows, " | "))

	q, err := db.Query(`SELECT message_id, status, error_name, error_message, step_count FROM agent_op_traces WHERE thread_id = ? ORDER BY created_at, id`, tid)
	if err != nil {
		t.Fatal(err)
	}
	for q.Next() {
		var mid, status string
		var en, em sql.NullString
		var steps sql.NullFloat64
		if err := q.Scan(&mid, &status, &en, &em, &steps); err != nil {
			t.Fatal(err)
		}
		st := "null"
		if steps.Valid {
			st = itoa(int(steps.Float64))
		}
		lines = append(lines, "op "+idOf(mid)+" status="+status+" error="+ns(en)+" message="+firstLine(ns(em))+" steps="+st)
	}
	q.Close()
	stepRows := 0
	if err := db.QueryRow(`SELECT COUNT(*) FROM agent_op_trace_steps WHERE thread_id = ?`, tid).Scan(&stepRows); err != nil {
		t.Fatal(err)
	}
	lines = append(lines, "step rows="+itoa(stepRows))

	if g4aTraceInGo() {
		if l := b24Log(t); strings.Contains(l, "[GoBridge] call") && from <= len(l) {
			if n := strings.Count(l[from:], "[GoBridge] call POST /__alma_go/turn/trace"); n != 0 {
				t.Errorf("G4a on: %d turn/trace call(s) reached Node", n)
			}
		}
	}
	goldenCompare(t, "turn-trace-g4a.golden.txt", lines)
}

// firstLine keeps an error's headline: the detail under it carries stack
// frames and the mock's port, which differ run to run and between the
// runner that streamed the turn.
func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}
