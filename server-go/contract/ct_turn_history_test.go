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
func TestTurnHistory(t *testing.T) { ctTurnHistory(t, "turn-history.golden.txt", true) }

// go-bridge(turnhistory), request build R4: the same history without the
// user's image, which prepare leaves to Go's runner for a Go turn (no file
// part, no image a Read result could carry: the vision leg, whose Read
// image goes inline, stays Node's prepare). A fourth leg adds a string tool input, a history Go does
// not convert exactly: the runner has Node's prepare code convert it
// (/__alma_go/turn/history-node). In go mode with R4 on, the runner
// converts every other leg; with ALMA_NODE_GEN_TURN_HISTORY=1 (or OWNER), none.
//
//	CT_UPDATE_GOLDEN=1 CT_RUN='TestCtTurnHistoryInGo$' sh server-go/scripts/contract.sh node
//	CT_RUN='TestCtTurnHistoryInGo$' sh server-go/scripts/contract.sh go
func TestCtTurnHistoryInGo(t *testing.T) {
	ctTurnHistory(t, "turn-history-in-go.golden.txt", false)
}

func ctTurnHistory(t *testing.T, golden string, userImage bool) {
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
	inRunner := !userImage && b24Turns() && os.Getenv("ALMA_NODE_GEN_TURN_HISTORY") != "1" && os.Getenv("ALMA_NODE_GEN_OWNER") != "1" &&
		os.Getenv("ALMA_NODE_GEN_REGISTRY") != "1"
	runnerCount := func(what string) int { return strings.Count(b24Log(t), ": history converted "+what) }

	c := newClient(t)
	ctActivityOff(t, c)
	llm := ctLLM(t)
	var lines []string
	legs := []struct {
		label, typ string
		extra      map[string]any
		vision     any
		kind       mockllm.Kind
	}{
		{"anthropic", "anthropic", nil, nil, mockllm.KindAnthropic},
		{"anthropic-vision", "anthropic", nil, true, mockllm.KindAnthropic},
		{"custom-chat-novision", "custom", map[string]any{"apiFormat": "openai-chat"}, false, mockllm.KindChat},
	}
	if !userImage {
		legs = append(legs, legs[0])
		legs[len(legs)-1].label = "anthropic-node-fallback"
	}
	for _, leg := range legs {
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
		u1 := []any{mcText("first question")}
		if userImage {
			u1 = append(u1, map[string]any{"type": "file", "mediaType": "image/png", "filename": "dot.png", "url": "data:image/png;base64," + png})
		}
		a1Extra := []any{}
		if leg.label == "anthropic-node-fallback" {
			a1Extra = append(a1Extra, bash("call_th_bash_str", "output-available", "{}", "o"))
		}
		msgs := []any{
			mcMsg(tid+"-u1", "", "user", u1...),
			mcMsg(tid+"-a1", tid+"-u1", "assistant", append([]any{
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
				mcText("Done looking.")}, a1Extra...)...,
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
		beforeGo, beforeNode := runnerCount("in Go"), runnerCount("by Node")
		ws := wsDial(t, "/ws/threads")
		evs := turnEvents(t, ws, generate(t, ws, tid, model, "third "+tag), tid)
		if indexOf(evs, 0, isType("generation_completed")) < 0 {
			t.Fatalf("%s: did not complete; types %v", leg.label, evTypes(evs))
		}
		inGo, byNode := runnerCount("in Go")-beforeGo, runnerCount("by Node")-beforeNode
		// A model that sees images gets Read's image inline: prepare keeps
		// that history (the strip and sentImages are Node's).
		legInRunner := inRunner && leg.vision != true
		switch {
		case legInRunner && b24HasLog(t) && leg.label == "anthropic-node-fallback" && byNode != 1:
			t.Fatalf("%s: the runner did not have Node convert the history (in Go %d, by Node %d)", leg.label, inGo, byNode)
		case legInRunner && b24HasLog(t) && leg.label != "anthropic-node-fallback" && inGo != 1:
			t.Fatalf("%s: the runner did not convert the history (in Go %d, by Node %d)", leg.label, inGo, byNode)
		case !legInRunner && inGo+byNode != 0:
			t.Fatalf("%s: the runner converted the history (in Go %d, by Node %d)", leg.label, inGo, byNode)
		case !legInRunner && goHistory && leg.label != "anthropic-node-fallback" && converted() == before:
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
	goldenCompare(t, golden, lines)
}
