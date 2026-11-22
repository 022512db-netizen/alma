//go:build contract

package contract

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// go-bridge(turnsystemtail), request build R5: the end of a turn's system
// prompt — the activity recorder's capability hint and, for a QuickChat
// turn, the Hummingbird guidance — and the thinking-binding ledger that
// binds a turn's thinking blocks to the prompt's hash. Three turns on one
// anthropic thread: the first thinks (its signature is bound to the final
// prompt), the second replays that thinking (same prompt: the signature is
// still bound), the third comes from QuickChat (another prompt: the block is
// stale and dropped). The golden is each request's system tail (from the
// activity section, or the Hummingbird section without it) and the thinking
// blocks its history carries. In go mode with R5 on, Go's runner appends the
// tail (server.log says so); with ALMA_NODE_GEN_SYSTEM_PROMPT=1 (or OWNER),
// Node's prepare does.
//
//	CT_UPDATE_GOLDEN=1 CT_RUN='TestCtTurnSystemTail$' sh server-go/scripts/contract.sh node
//	CT_RUN='TestCtTurnSystemTail$' sh server-go/scripts/contract.sh go
func TestCtTurnSystemTail(t *testing.T) {
	c := newClient(t)
	ctActivityOff(t, c)
	llm := ctLLM(t)
	model := b5Provider(t, c, llm, "anthropic", nil, nil)
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	tag := uniq("ct-st")
	llm.On(mockllm.MatchUserText("one "+tag), mockllm.Reply{Reasoning: "pondering " + tag, Text: "first " + tag})
	llm.On(mockllm.MatchUserText("two "+tag), mockllm.Reply{Text: "second " + tag})
	llm.On(mockllm.MatchUserText("three "+tag), mockllm.Reply{Text: "third " + tag})

	inRunner := b24Turns() && os.Getenv("ALMA_NODE_GEN_SYSTEM_PROMPT") != "1" && os.Getenv("ALMA_NODE_GEN_OWNER") != "1" &&
		os.Getenv("ALMA_NODE_GEN_REGISTRY") != "1"
	appended := func() int { return strings.Count(b24Log(t), ": system prompt tail appended in Go") }
	sig := regexp.MustCompile(`sig_mock_\d+`)

	ws := wsDial(t, "/ws/threads")
	var lines []string
	for _, turn := range []struct {
		text  string
		quick bool
	}{{"one", false}, {"two", false}, {"three", true}} {
		before := appended()
		mark := ws.mark()
		data := map[string]any{
			"threadId": tid, "model": model, "enabledMCPServerIds": []string{},
			"userMessage": map[string]any{"role": "user", "parts": []any{mcText(turn.text + " " + tag)}},
		}
		if turn.quick {
			data["fromQuickChat"] = true
		}
		ws.send(map[string]any{"type": "generate_response", "data": data})
		evs := turnEvents(t, ws, mark, tid)
		if indexOf(evs, 0, isType("generation_completed")) < 0 {
			t.Fatalf("%s: did not complete; types %v", turn.text, evTypes(evs))
		}
		switch n := appended() - before; {
		case inRunner && b24HasLog(t) && n != 1:
			t.Fatalf("%s: the runner did not append the system tail (%d log lines)", turn.text, n)
		case !inRunner && n != 0:
			t.Fatalf("%s: the runner appended the system tail with R5 off", turn.text)
		}
		var req *mockllm.Request
		reqs := llm.RequestsOf(mockllm.KindAnthropic)
		for i := range reqs {
			if r := &reqs[i]; r.IsGeneration() && strings.Contains(r.LastUserText(), turn.text+" "+tag) {
				req = r
			}
		}
		if req == nil {
			t.Fatalf("%s: no anthropic request", turn.text)
		}
		var system string
		switch s := req.JSON["system"].(type) {
		case string:
			system = s
		case []any:
			for _, b := range s {
				system += str(dig(b, "text"))
			}
		}
		tail := ""
		if i := strings.Index(system, "## Activity Recorder"); i >= 0 {
			tail = system[i:]
		} else if i := strings.Index(system, "<hummingbird_context_guidance>"); i >= 0 {
			tail = system[i:]
		}
		var thinking []string
		msgs, _ := req.JSON["messages"].([]any)
		for _, m := range msgs {
			parts, _ := dig(m, "content").([]any)
			for _, p := range parts {
				if dig(p, "type") == "thinking" {
					thinking = append(thinking, fmt.Sprintf("%s/%s", str(dig(p, "thinking")), sig.ReplaceAllString(str(dig(p, "signature")), "sig_mock_N")))
				}
			}
		}
		lines = append(lines, fmt.Sprintf("%s quick=%t thinking=%q", turn.text, turn.quick, thinking),
			fmt.Sprintf("%s tail=%q", turn.text, strings.ReplaceAll(tail, tag, "<tag>")))
	}
	for i := range lines {
		lines[i] = strings.ReplaceAll(lines[i], tag, "<tag>")
	}
	goldenCompare(t, "turn-system-tail.golden.txt", lines)
}

// ctActivityOff turns the activity recorder off for one test. Once a test
// built the recorder's store (TestCtActivityRecorder*, TestCtMiscB34, earlier
// in a full run), every later turn carries the activity hint and keeps its
// history in Node; a golden recorded alone has neither.
func ctActivityOff(t *testing.T, c *ctClient) {
	t.Helper()
	ctPatchSettingsUndo(t, c, map[string]any{"activityRecorder": map[string]any{"enabled": false}})
}
