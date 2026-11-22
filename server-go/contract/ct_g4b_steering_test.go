//go:build contract

package contract

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// G4b (PLAN.md): a Go turn's steering is Go's own. Two turns on one thread,
// each steered while it streams: the first by a steer_generation frame, the
// second by a plain generate_response that folds into the running turn. The
// golden holds the request the fold continues with (the steer after the
// reply so far), the thread's rows with their tree (parent, depth, the
// steering flag) and the settled bubble's part states.
//
// The golden is recorded in node mode:
//
//	CT_UPDATE_GOLDEN=1 CT_RUN='TestCtTurnSteeringG4b$' sh server-go/scripts/contract.sh node
//
// In go mode with G4b on (no ALMA_NODE_GEN_STEERING/_OWNER/_REGISTRY) and
// the bridge trace on, no turn/steering call reaches Node.
func g4bSteeringInGo() bool {
	return b24Turns() && os.Getenv("ALMA_NODE_GEN_STEERING") != "1" && os.Getenv("ALMA_NODE_GEN_OWNER") != "1" &&
		os.Getenv("ALMA_NODE_GEN_REGISTRY") != "1"
}

func TestCtTurnSteeringG4b(t *testing.T) {
	c, llm, model, ws, r := b28Setup(t)
	tag := uniq("ct-g4b")
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	from := b25LogLen(t)
	norm := func(s string) string { return strings.NewReplacer(tag, "<tag>", tid, "TID").Replace(s) }
	var lines []string

	for i, typ := range []string{"steer_generation", "generate_response"} {
		base := fmt.Sprintf("base%d %s", i+1, tag)
		in := fmt.Sprintf("steer%d %s", i+1, tag)
		llm.On(tfStream(in), mockllm.Reply{Text: fmt.Sprintf("steered%d %s", i+1, tag)})
		llm.On(tfStream(base), mockllm.Reply{Text: "a slow answer that streams for a while", ChunkSize: 2, Delay: 60 * time.Millisecond})
		// route: WS /ws/threads
		mark := generate(t, ws, tid, model, base)
		r.waitAssistant(mark, tid)
		r.waitJSON(mark, tid, "text_append", "streamed text")
		smark := tfSend(ws, typ, map[string]any{"threadId": tid, "model": model, "userMessage": tfUser(in), "enabledMCPServerIds": []any{}})
		ws.waitFor(smark, 10*time.Second, "steering row", func(m map[string]any) bool {
			return m["type"] == "message_added" && dig(m, "data", "threadId") == tid && dig(m, "data", "metadata", "steering") == true
		})
		turnEvents(t, ws, mark, tid)
		tfIdle(t, c, tid)

		// The request the fold continued with: the reply so far, then the steer.
		var req []string
		for _, q := range llm.RequestsOf(mockllm.KindChat, mockllm.KindResponses, mockllm.KindAnthropic) {
			if !q.IsGeneration() || !strings.Contains(q.LastUserText(), in) {
				continue
			}
			msgs, _ := q.JSON["messages"].([]any)
			if msgs == nil {
				msgs, _ = q.JSON["input"].([]any)
			}
			for _, m := range msgs {
				role := str(dig(m, "role"))
				if role == "system" || role == "developer" {
					continue
				}
				content := dig(m, "content")
				if parts, ok := content.([]any); ok {
					// The turn context (date, mood, sent-at) is the clock's, not the fold's.
					for _, p := range parts {
						if pm, ok := p.(map[string]any); ok && strings.HasPrefix(str(pm["text"]), "[Context:") {
							pm["text"] = "<context>"
						} else if ok && strings.HasPrefix(str(pm["text"]), "[Message sent-at:") {
							pm["text"] = "<sent-at>"
						}
					}
				}
				req = append(req, role+":"+norm(jsonStr(content)))
			}
			break
		}
		lines = append(lines, fmt.Sprintf("%s: request %s", typ, strings.Join(req, " | ")))
	}

	ids, rows := tfRows(t, c, tid)
	names := map[string]string{}
	for i, id := range ids {
		names[id] = fmt.Sprintf("R%d", i+1)
	}
	for _, id := range ids {
		row := rows[id]
		parent := "null"
		if p := str(dig(row, "parentId")); p != "" {
			parent = names[p]
			if parent == "" {
				parent = "?"
			}
		}
		var states []string
		parts, _ := dig(row, "message", "parts").([]any)
		for _, p := range parts {
			if typ := str(dig(p, "type")); typ == "text" || typ == "reasoning" {
				states = append(states, typ+"/"+str(dig(p, "state")))
			}
		}
		lines = append(lines, fmt.Sprintf("%s %s parent=%s depth=%s steering=%v text=%q parts=%v", names[id], str(dig(row, "message", "role")), parent,
			jsonStr(dig(row, "depth")), dig(row, "metadata", "steering") == true, norm(assistantText(row)), states))
	}

	if g4bSteeringInGo() && b24HasLog(t) {
		b27Lines(t, from, 2, "[Steering] folded 1 steering message(s) into Go turn on thread "+tid, "(fold run by Go)")
		// The add half: Go wrote each steering row and queued it in Node.
		b27Lines(t, from, 2, "[genctl] thread "+tid+": steer of go turn ", "served in Go (row and queue)")
		b27Lines(t, from, 2, "[Steering] queued user message for in-flight generation on thread "+tid, "row written by Go")
	}
	b28Clean(t)
	goldenCompare(t, "turn-steering-g4b.golden.txt", lines)
}
