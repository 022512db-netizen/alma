//go:build contract

package contract

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// G5c-1: finalizeTurn's quick reply suggestions — Node's own run in node
// mode and with the kill switch; Go's (server-go/internal/afterturn) after
// the finish for a Go turn. The golden keeps the tool-model request (whole
// body), the message_updated metadata and the stored suggestions; a second
// turn whose answer grounds only one suggestion (sanitized to none) writes nothing.

// g5cAfterTurnInGo: a Go turn runs its after-turn steps itself.
func g5cAfterTurnInGo() bool {
	return b24Turns() && os.Getenv("ALMA_GO_ROUTES") != "off" &&
		os.Getenv("ALMA_NODE_GEN_FINALIZE") != "1" && os.Getenv("ALMA_NODE_GEN_OWNER") != "1" &&
		os.Getenv("ALMA_NODE_GEN_REGISTRY") != "1"
}

// g5cSlot: the assistant row's slot id is random per run.
var g5cSlot = regexp.MustCompile(`"slotId":"[^"]*"`)

// g5cMeta is the broadcast metadata without the turn's own usage and
// usedMemories: both follow the memories earlier tests left in the shared
// server, not the after-turn step.
func g5cMeta(v any) any {
	m, ok := v.(map[string]any)
	if !ok {
		return v
	}
	out := map[string]any{}
	for k, x := range m {
		if k != "usage" && k != "usedMemories" {
			out[k] = x
		}
	}
	return out
}

func isSuggestionsReq(tag string) func(*mockllm.Request) bool {
	return func(r *mockllm.Request) bool {
		return bytes.Contains(r.Body, []byte("quick reply suggestion analyzer")) && bytes.Contains(r.Body, []byte(tag))
	}
}

func TestCtAfterTurnSuggestionsG5(t *testing.T) {
	c := newClient(t)
	db := ctDB(t)
	llm := ctLLM(t)
	model := b5Provider(t, c, llm, "openai", nil, nil)
	mcToolModel(t, c, model)
	// No memories: a turn here would otherwise save one that later tests
	// (TestCtTurnAnalyses) retrieve, and earlier tests' memories would
	// reach this request.
	ctPatchSettingsUndo(t, c, map[string]any{"memory": map[string]any{"enabled": false}})
	ws := wsDial(t, "/ws/threads")

	// Only the current run's rules answer: a later turn's system prompt can
	// carry an earlier run's text (memories), which must not pick its reply.
	var current atomic.Value
	current.Store("")
	t.Cleanup(func() { current.Store("") })
	run := func(name, answer, suggestions string, wantWrite bool) []string {
		tag := uniq("ct-g5s")
		current.Store(tag)
		live := func() bool { return current.Load() == tag }
		tid := str(ctThread(t, c, map[string]any{"model": model, "title": "fixed " + tag})["id"])
		llm.On(func(r *mockllm.Request) bool { return live() && isSuggestionsReq(tag)(r) }, mockllm.Reply{Text: suggestions})
		llm.On(func(r *mockllm.Request) bool {
			return live() && bytes.Contains(r.Body, []byte(tag)) && !isSuggestionsReq(tag)(r) && !isTitleReq(tag)(r)
		}, mockllm.Reply{Text: answer + " " + tag})
		from := b25LogLen(t)
		mark := ws.mark()
		titleTurn(t, c, ws, model, tid, "help me with "+tag)

		var mid string
		var frame map[string]any
		if wantWrite {
			ws.waitFor(mark, 30*time.Second, "message_updated with suggestions", func(m map[string]any) bool {
				if m["type"] == "message_updated" && dig(m, "data", "threadId") == tid && dig(m, "data", "metadata", "suggestions") != nil {
					frame = m
					return true
				}
				return false
			})
			mid = str(dig(frame, "data", "id"))
		} else if b24HasLog(t) {
			needle := "[Suggestions] AI-generated 0 suggestions"
			deadline := time.Now().Add(60 * time.Second)
			for b27Count(t, from, needle) < 1 {
				if time.Now().After(deadline) {
					var seen []string
					for _, l := range strings.Split(b24Log(t)[from:], "\n") {
						if strings.Contains(l, "[Suggestions]") || strings.Contains(l, "after-turn") || strings.Contains(l, tid) {
							seen = append(seen, l)
						}
					}
					t.Fatalf("%s: no %q in 60s; %d request(s); log:\n%s", name, needle, len(suggestionsReqs(llm, tag)), strings.Join(seen, "\n"))
				}
				time.Sleep(100 * time.Millisecond)
			}
		} else {
			eventually(t, 30*time.Second, "suggestions request", func() bool { return len(suggestionsReqs(llm, tag)) >= 1 })
			time.Sleep(time.Second)
		}
		norm := func(s string) string {
			s = strings.ReplaceAll(strings.ReplaceAll(s, tag, "TAG"), tid, "TID")
			if mid != "" {
				s = strings.ReplaceAll(s, mid, "MID")
			}
			return g5cSlot.ReplaceAllString(turnFinalizeNorm(b22TS.ReplaceAllString(s, "<ts>")), `"slotId":"<slot>"`)
		}
		var lines []string
		reqs := suggestionsReqs(llm, tag)
		lines = append(lines, name+" requests: "+itoa(len(reqs)))
		for _, r := range reqs {
			lines = append(lines, name+" request: "+r.Method+" "+r.Path+" "+norm(string(r.Body)))
		}
		if frame != nil {
			b, _ := json.Marshal(g5cMeta(dig(frame, "data", "metadata")))
			lines = append(lines, name+" message_updated: "+norm(string(b)))
		}
		var stored sql.NullString
		if err := db.QueryRow(`SELECT json_extract(metadata, '$.suggestions') FROM chat_messages WHERE thread_id = ? AND json_extract(message, '$.role') = 'assistant'`, tid).Scan(&stored); err != nil {
			t.Fatal(err)
		}
		lines = append(lines, name+" stored: "+norm(stored.String))
		if b24HasLog(t) {
			needle := "suggestions, endResources, skill run in Go"
			want := 0
			if g5cAfterTurnInGo() {
				want = 1
			}
			if k := b27Count(t, from, "[turn-finish] thread "+tid+": ", needle); k != want {
				t.Errorf("%s: %d suggestions run(s) in Go, want %d", name, k, want)
			}
			if k := b27Count(t, from, "suggestions to Node ("); k != 0 {
				t.Errorf("%s: %d suggestions run(s) fell back to Node", name, k)
			}
			if k := b27Count(t, from, "written by Node"); k != 0 {
				t.Errorf("%s: %d write(s) fell back to Node", name, k)
			}
		}
		return lines
	}

	answer := "I can do one of these: 1. Add tests 2. Fix the bug. Which would you prefer? (yes/no is not enough)"
	lines := run("grounded", answer,
		"Here you go:\n```json\n{\"suggestions\": [\"Add tests\", \" Fix the bug \", \"add TESTS\", \"Deploy it\", \"`npm test`\", 7]}\n```", true)
	lines = append(lines, run("one", answer, `{"suggestions": ["Add tests", "Ship"]}`, false)...)
	goldenCompare(t, "afterturn-suggestions-g5.golden.txt", lines)
}

func suggestionsReqs(llm *mockllm.Server, tag string) []mockllm.Request {
	var out []mockllm.Request
	for _, r := range llm.Requests() {
		if isSuggestionsReq(tag)(&r) {
			out = append(out, r)
		}
	}
	return out
}
