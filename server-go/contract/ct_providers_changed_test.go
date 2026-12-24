//go:build contract

package contract

import (
	"testing"
	"time"
)

// The phones have /ws/threads and no /ws/providers: a model's context window
// set on the computer reaches them there (Discord: Blues), said once for a
// burst of changes.
func TestCtProvidersChangedOnThreadsSocket(t *testing.T) {
	if ctServer() == "node" {
		t.Skip("Go's own frame")
	}
	c := newClient(t)
	llm := ctLLM(t)
	llm.SetModels("ct-m")
	p, _ := ctProvider(t, c, llm, "openai")
	id := str(p["id"])
	time.Sleep(time.Second) // the word for the provider just made

	ws := wsDial(t, "/ws/threads")
	mark := ws.mark()
	for _, n := range []int{100_000, 200_000, 300_000} {
		c.put("/api/providers/"+esc(id)+"/models", map[string]any{
			"models":          []string{"ct-m"},
			"availableModels": []any{map[string]any{"id": "ct-m", "capabilityOverrides": map[string]any{"contextWindow": n}}},
		}).Want(200)
	}
	ws.waitFor(mark, 5*time.Second, "providers_changed", isType("providers_changed"))
	time.Sleep(time.Second)
	n := 0
	for _, m := range ws.since(mark) {
		if m["type"] == "providers_changed" {
			n++
		}
	}
	if n > 2 {
		t.Fatalf("three quick changes were told %d times", n)
	}
}
