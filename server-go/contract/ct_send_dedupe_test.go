//go:build contract

package contract

import (
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// TestCtSendDedupe (Discord: pseudoyu, 0.4.1082): a client resent a send
// whose echo was slow — the same frame, the same optimisticId — and each copy
// landed on the now-busy thread as one more user row and steer. A send is
// taken once per (thread, optimisticId): the copies sent while the turn
// streams, and one sent after it ended, write no row, steer nothing and run
// nothing; the sender gets the original row's message_added again.
//
//	CT_RUN='TestCtSendDedupe$' sh server-go/scripts/contract.sh node|go
func TestCtSendDedupe(t *testing.T) {
	c, llm, model, ws, r := b28Setup(t)
	tag := uniq("ct-dedupe")
	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	oid := "optimistic-" + tag
	text := "only once " + tag
	llm.On(tfStream(text), mockllm.Reply{Text: "a slow answer that streams for a while", ChunkSize: 2, Delay: 60 * time.Millisecond})
	frame := func() int {
		// route: WS /ws/threads
		return tfSend(ws, "generate_response", map[string]any{"threadId": tid, "model": model, "userMessage": tfUser(text),
			"enabledMCPServerIds": []any{}, "userMessageMetadata": map[string]any{"optimisticId": oid}})
	}
	added := func(m map[string]any) bool {
		return m["type"] == "message_added" && dig(m, "data", "threadId") == tid && dig(m, "data", "metadata", "optimisticId") == oid
	}

	mark := frame()
	r.waitAssistant(mark, tid)
	r.waitJSON(mark, tid, "text_append", "streamed text")
	for i := 0; i < 2; i++ {
		rm := frame()
		ws.waitFor(rm, 10*time.Second, "the original row re-acked", added)
	}
	turnEvents(t, ws, mark, tid)
	tfIdle(t, c, tid)
	rm := frame() // after the turn: still the same send
	ws.waitFor(rm, 10*time.Second, "the original row re-acked after the turn", added)
	time.Sleep(500 * time.Millisecond)

	users, steering := 0, 0
	for _, row := range c.get("/api/threads/" + esc(tid) + "/messages").Want(200).Arr() {
		if dig(row, "message", "role") != "user" {
			continue
		}
		users++
		if dig(row, "metadata", "steering") == true {
			steering++
		}
	}
	gens := 0
	for _, q := range llm.RequestsOf(mockllm.KindChat, mockllm.KindResponses, mockllm.KindAnthropic) {
		if q.IsGeneration() && strings.Contains(q.LastUserText(), text) {
			gens++
		}
	}
	if users != 1 || steering != 0 || gens != 1 {
		t.Fatalf("one send sent 4 times: %d user rows (%d steering), %d generations; want 1, 0, 1", users, steering, gens)
	}
	if !tfIdleNow(c, tid) {
		t.Fatal("a repeat started a turn")
	}
	b28Clean(t)
}

func tfIdleNow(c *ctClient, tid string) bool {
	return c.get("/api/threads/" + esc(tid)).Want(200).Obj()["isGenerating"] == false
}
