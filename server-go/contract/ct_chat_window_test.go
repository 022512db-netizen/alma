//go:build contract

package contract

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/yetone/alma/server-go/internal/mockllm"
)

// A context window set for one chat (metadata.contextWindows) is that chat's
// alone: over the model's own setting, 0 for automatic, taken along by a
// branch, and told to every client (Discord: tangcuyu).
func TestCtChatContextWindow(t *testing.T) {
	c := newClient(t)
	db := ctDB(t)
	llm := ctLLM(t)
	prov, model := ctProvider(t, c, llm, "custom")
	c.put("/api/providers/"+esc(str(prov["id"]))+"/models", map[string]any{
		"models":          []string{"mock-custom"},
		"availableModels": []any{map[string]any{"id": "mock-custom", "capabilityOverrides": map[string]any{"contextWindow": 150000}}},
	}).Want(200)
	ws := wsDial(t, "/ws/threads")

	tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
	other := str(ctThread(t, c, map[string]any{"model": model})["id"])
	for _, id := range []string{tid, other} { // an empty chat's gauge is a fixed one
		ctExec(t, db, `INSERT INTO chat_messages (id, thread_id, parent_id, depth, message, metadata, timestamp, created_at, updated_at) VALUES (?, ?, NULL, 0, ?, NULL, '2026-03-01T10:00:00.000Z', '2026-03-01T10:00:00.000Z', '2026-03-01T10:00:00.000Z')`,
			id+"-u", id, `{"id":"`+id+`-u","role":"user","parts":[{"type":"text","text":"hello"}]}`)
	}
	gauge := func(id string) map[string]any {
		return c.get("/api/threads/" + esc(id) + "/context-usage?model=" + esc(model)).Want(200).Obj()
	}
	check := func(what, id string, window, own any) {
		t.Helper()
		g := gauge(id)
		if window != nil && g["contextWindow"] != window || g["chatContextWindow"] != own {
			t.Fatalf("%s: contextWindow %v, chatContextWindow %v; want %v, %v", what, g["contextWindow"], g["chatContextWindow"], window, own)
		}
	}
	told := func(mark int) int {
		n := 0
		for _, m := range ws.since(mark) {
			if m["type"] == "providers_changed" {
				n++
			}
		}
		return n
	}
	set := func(windows map[string]any) {
		t.Helper()
		c.put("/api/threads/"+esc(tid), map[string]any{"metadata": map[string]any{"contextWindows": windows}, "skipUpdatedAt": true}).Want(200)
	}
	time.Sleep(500 * time.Millisecond) // the provider's own notice
	check("at first", tid, 150000.0, nil)

	mark := ws.mark()
	set(map[string]any{model: 60000})
	eventually(t, 5*time.Second, "providers_changed", func() bool { return told(mark) == 1 })
	check("its own", tid, 60000.0, 60000.0)
	check("the other chat", other, 150000.0, nil)

	// The same windows again, or another key: nothing to tell.
	mark = ws.mark()
	set(map[string]any{model: 60000})
	c.put("/api/threads/"+esc(tid), map[string]any{"metadata": map[string]any{"ctOther": 1}, "skipUpdatedAt": true}).Want(200)
	time.Sleep(700 * time.Millisecond)
	if n := told(mark); n != 0 {
		t.Fatalf("told %d times of no change", n)
	}
	check("another key", tid, 60000.0, 60000.0)

	// A branch takes it along.
	br := c.post("/api/threads/"+esc(tid)+"/branch", map[string]any{"targetMessageId": tid + "-u"}).Want(201).Obj()
	bid := str(br["id"])
	if bid == "" {
		bid = str(dig(br, "thread", "id"))
	}
	t.Cleanup(func() { c.del("/api/threads/" + esc(bid)) })
	check("the branch", bid, 60000.0, 60000.0)

	// 0 is automatic: not the model's 150000.
	set(map[string]any{model: 0})
	if g := gauge(tid); g["contextWindow"] == 150000.0 || g["contextWindow"] == 60000.0 || g["chatContextWindow"] != 0.0 {
		t.Fatalf("automatic: %v", g)
	}
	set(map[string]any{})
	check("follows the model again", tid, 150000.0, nil)
}

// The chat's own window is the one a turn compacts at, in both directions;
// another chat on the model keeps the model's.
func TestCtChatContextWindowCompacts(t *testing.T) {
	c := newClient(t)
	ctSandboxHome(t, c)
	ctActivityOff(t, c)
	llm := ctLLM(t)
	isSummary := func(q *mockllm.Request) bool {
		b := string(q.Body)
		return strings.Contains(b, "You are writing a context checkpoint") || strings.Contains(b, "You are updating a context checkpoint")
	}
	llm.On(isSummary, mockllm.Reply{Text: "## summary"})
	ws := wsDial(t, "/ws/threads")
	for _, k := range []struct {
		name       string
		model, own int // own 0: the chat has none
		compacts   bool
	}{{"smaller", 1000000, 200000, true}, {"none", 1000000, 0, false}, {"larger", 200000, 1000000, false}} {
		t.Run(k.name, func(t *testing.T) {
			model := b6Provider(t, c, "moonshot", llm.URL+"/v1", "mock-chatwin-"+k.name, nil)
			b6WindowModel(t, c, model, k.model)
			tag := "ct-chatwin-" + k.name
			tid := str(ctThread(t, c, map[string]any{"model": model})["id"])
			if k.own > 0 {
				c.put("/api/threads/"+esc(tid), map[string]any{"metadata": map[string]any{"contextWindows": map[string]any{model: k.own}}, "skipUpdatedAt": true}).Want(200)
			}
			turnOf := func(text string) func(q *mockllm.Request) bool {
				return func(q *mockllm.Request) bool {
					return q.Stream && !isSummary(q) && strings.Contains(q.LastUserText(), text)
				}
			}
			for i := 0; i < 5; i++ {
				text := fmt.Sprintf("%s-seed-%d hello", tag, i)
				reply := mockllm.Reply{Text: fmt.Sprintf("%s-reply-%d", tag, i) + c5Pad}
				if i == 4 {
					reply.Usage = &mockllm.Usage{Input: 190000, Output: 20}
				}
				llm.Once(turnOf(text), reply)
				turnEvents(t, ws, generate(t, ws, tid, model, text+c5Pad), tid)
			}
			llm.Once(turnOf(tag+"-go"), mockllm.Reply{Text: "done"})
			turnEvents(t, ws, generate(t, ws, tid, model, tag+"-go"), tid)
			n := 0
			for _, q := range llm.Requests() {
				if isSummary(&q) && strings.Contains(string(q.Body), tag) {
					n++
				}
			}
			if (n > 0) != k.compacts {
				t.Fatalf("model %d, chat %d: %d summary calls, want compaction %v", k.model, k.own, n, k.compacts)
			}
		})
	}
}
