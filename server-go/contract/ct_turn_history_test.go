//go:build contract

package contract

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// go-bridge(turnhistory): a turn's history conversion (Go's history.go in
// go mode, prepareTurnRequest's normalize → rehydrate → convert → sanitize
// in node mode). Each leg imports a thread whose history has the cases
// normalizeMessagesForConversion rewrites (interrupted and permission-denied
// tool calls, a duplicate toolCallId, non-object inputs, a run_script
// result, blank text, a hollow assistant), Read results (text, an image
// restored from gallery_cache, a corrupted image payload), a dynamic tool
// and a user image, then runs one turn; the golden is the provider
// request's history (everything before the turn's own user message).
//
//	CT_UPDATE_GOLDEN=1 CT_RUN=TestTurnHistory sh server-go/scripts/contract.sh node
//	CT_RUN=TestTurnHistory sh server-go/scripts/contract.sh go
//	ALMA_NODE_TURN_HISTORY=1 CT_RUN=TestTurnHistory sh server-go/scripts/contract.sh go
func TestTurnHistory(t *testing.T) {
	data := os.Getenv("ALMA_CT_DATA")
	if data == "" {
		t.Skip("ALMA_CT_DATA unset: gallery_cache is unknown")
	}
	const png = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=="
	raw, _ := base64.StdEncoding.DecodeString(png)
	cache := filepath.Join(data, "gallery_cache")
	if err := os.MkdirAll(cache, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cache, "ct-turn-history.png"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	goHistory := os.Getenv("ALMA_CT_SERVER") == "go" && os.Getenv("ALMA_NODE_TURN_HISTORY") != "1"
	converted := func() int { return strings.Count(b24Log(t), "[turnhistory] converted ") }

	c := newClient(t)
	llm := ctLLM(t)
	var lines []string
	for _, leg := range []struct {
		label, typ string
		extra      map[string]any
		vision     any
		kind       mockllm.Kind
	}{
		{"anthropic", "anthropic", nil, nil, mockllm.KindAnthropic},
		{"anthropic-vision", "anthropic", nil, true, mockllm.KindAnthropic},
		{"custom-chat-novision", "custom", map[string]any{"apiFormat": "openai-chat"}, false, mockllm.KindChat},
	} {
		var modelExtra map[string]any
		if leg.vision != nil {
			modelExtra = map[string]any{"capabilityOverrides": map[string]any{"functionCalling": true, "vision": leg.vision}}
		}
		model := b5Provider(t, c, llm, leg.typ, leg.extra, modelExtra)
		tag := uniq("ct-th")
		llm.On(func(r *mockllm.Request) bool { return r.IsGeneration() && strings.Contains(r.LastUserText(), tag) }, mockllm.Reply{Text: "done " + tag})
		tid := uniq("ct-th-thread")
		bash := func(id, state string, input, output any) map[string]any {
			p := map[string]any{"type": "tool-Bash", "toolCallId": id, "state": state, "input": input}
			if output != nil {
				p["output"] = output
			}
			return p
		}
		readPart := func(id string, output any) map[string]any {
			return map[string]any{"type": "tool-Read", "toolCallId": id, "state": "output-available", "input": map[string]any{"file_path": "/tmp/ct-th.txt"}, "output": output}
		}
		msgs := []any{
			mcMsg(tid+"-u1", "", "user", mcText("first question"),
				map[string]any{"type": "file", "mediaType": "image/png", "filename": "dot.png", "url": "data:image/png;base64," + png}),
			mcMsg(tid+"-a1", tid+"-u1", "assistant",
				map[string]any{"type": "step-start"},
				map[string]any{"type": "reasoning", "text": "thinking it over", "state": "done"},
				mcText("   "),
				mcText("Let me look."),
				readPart("call_th_read_text", map[string]any{"content": "line one\nline two", "file_path": "/tmp/ct-th.txt"}),
				readPart("call_th_read_img", map[string]any{"content": "Image file: dot.png", "is_image": true, "mime_type": "image/png", "image_cache_file": "ct-turn-history.png"}),
				readPart("call_th_read_bad", map[string]any{"content": "Image file: bad.png", "is_image": true, "mime_type": "image/png", "image_base64": "abc…[redacted 10 chars]"}),
				bash("call_th_bash", "output-available", map[string]any{"command": "echo hi", "description": "x"}, map[string]any{"stdout": "hi\n", "exitCode": 0}),
				bash("call_th_bash", "output-available", nil, "dup out"),
				bash("call_th_bash_int", "input-available", map[string]any{"command": "sleep 9"}, nil),
				map[string]any{"type": "tool-Glob", "toolCallId": "call_th_glob", "state": "output-error", "input": []any{"x"}, "errorText": "bad glob"},
				map[string]any{"type": "tool-Write", "toolCallId": "call_th_write", "state": "permission-denied", "input": map[string]any{"file_path": "/tmp/x"}},
				map[string]any{"type": "tool-Edit", "toolCallId": "call_th_edit", "state": "approval-responded", "input": map[string]any{"file_path": "/tmp/y"}, "output": "edited"},
				map[string]any{"type": "tool-run_script", "toolCallId": "call_th_ptc", "state": "output-available", "input": map[string]any{"code": "x"},
					"output": map[string]any{"result": "r", "toolCalls": []any{map[string]any{"name": "Read", "ok": true, "durationMs": 3, "input": map[string]any{"a": 1}, "output": "big"}}}},
				map[string]any{"type": "dynamic-tool", "toolName": "ct_dyn_tool", "toolCallId": "call_th_dyn", "state": "output-available", "input": map[string]any{}, "output": map[string]any{"ok": true}},
				mcText("Done looking."),
			),
			mcMsg(tid+"-a2", tid+"-a1", "assistant", map[string]any{"type": "reasoning", "text": "only thoughts", "state": "done"}),
			mcMsg(tid+"-u2", tid+"-a2", "user", mcText("second question")),
			mcMsg(tid+"-a3", tid+"-u2", "assistant", mcText("second answer")),
		}
		// Fixed times: the sent-at headers carry them.
		for i, m := range msgs {
			m.(map[string]any)["_createdAt"] = fmt.Sprintf("2026-01-02T03:04:%02d.000Z", i)
		}
		mcImportThread(t, c, map[string]any{"id": tid, "model": model, "messages": msgs})
		// Opening the thread lays its activePath down (an imported thread
		// has none, and a turn reads only the path).
		if th := c.get("/api/threads/" + esc(tid)).Want(200).Obj(); len(th["messages"].([]any)) != len(msgs) {
			t.Fatalf("%s: imported %d messages, thread has %d", leg.label, len(msgs), len(th["messages"].([]any)))
		}
		before := converted()
		ws := wsDial(t, "/ws/threads")
		evs := turnEvents(t, ws, generate(t, ws, tid, model, "third "+tag), tid)
		if indexOf(evs, 0, isType("generation_completed")) < 0 {
			t.Fatalf("%s: did not complete; types %v", leg.label, evTypes(evs))
		}
		if goHistory && converted() == before {
			t.Fatalf("%s: Go did not convert the history (server.log has no new [turnhistory] line)", leg.label)
		}
		// The turn's request is the one that carries the history (a title
		// request also ends with the user's text).
		var req *mockllm.Request
		reqs := llm.RequestsOf(leg.kind)
		for i := range reqs {
			r := &reqs[i]
			if r.IsGeneration() && strings.Contains(r.LastUserText(), "third "+tag) {
				n, _ := r.JSON["messages"].([]any)
				if req == nil || len(n) > len(req.JSON["messages"].([]any)) {
					req = r
				}
			}
		}
		if req == nil {
			t.Fatalf("%s: no %s request", leg.label, leg.kind)
		}
		hist, _ := req.JSON["messages"].([]any)
		var kept []any
		for _, m := range hist {
			if mm, ok := m.(map[string]any); ok && (mm["role"] == "system" || mm["role"] == "developer") {
				continue
			}
			kept = append(kept, m)
		}
		if len(kept) == 0 {
			t.Fatalf("%s: empty history", leg.label)
		}
		dump := string(mustJSON(kept[:len(kept)-1]))
		dump = strings.ReplaceAll(dump, data, "<data>")
		dump = strings.ReplaceAll(dump, tid, "<thread>")
		lines = append(lines, fmt.Sprintf("%s messages=%d %s", leg.label, len(kept), dump))
	}
	goldenCompare(t, "turn-history.golden.txt", lines)
}
