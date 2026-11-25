//go:build e2e

package app

import (
	"encoding/json"
	"os"
	"strconv"
	"testing"
	"time"
)

// TestE2EMerCJK: a long Chinese reply with a big CJK flowchart, in a
// herdr chat, scrolled through.
func TestE2EMerCJK(t *testing.T) {
	md, err := os.ReadFile("testdata/mer_cjk_reply.md")
	if err != nil {
		t.Fatal(err)
	}
	hdcE2EFixture = func(fx *hdcFixture) {
		items := []any{
			map[string]any{"id": "u1", "kind": "user", "text": "repos?", "time": "2026-11-02T09:00:00Z"},
			map[string]any{"id": "a1", "kind": "assistant", "text": string(md), "time": "2026-11-02T09:01:00Z"},
		}
		var chat map[string]any
		json.Unmarshal(fx.Chats["p2"], &chat)
		chat["page"] = map[string]any{"start": 0, "end": len(items), "items": items}
		fx.Chats["p2"], _ = json.Marshal(chat)
	}
	t.Cleanup(func() { hdcE2EFixture = nil })
	e := hdcE2ESetup(t, true)
	tt := e.tt
	e.cur = "p2"
	tt.Frame()
	e.until(t, "reply", func() bool { return tt.HasText("repos?") })
	e.idle(500 * time.Millisecond)
	for i := 0; i < 8; i++ {
		shot(t, tt, "mer-cjk-"+strconv.Itoa(i))
		tt.Wheel(800, 400, 0, -500)
		e.idle(300 * time.Millisecond)
	}
}
