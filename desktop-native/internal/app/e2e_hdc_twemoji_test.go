//go:build e2e

package app

// herdr's conversation draws emoji as Twemoji, as Alma's messages do.

import (
	"encoding/json"
	"testing"
)

func TestE2EHdcTwemoji(t *testing.T) {
	hdcE2EFixture = func(fx *hdcFixture) {
		items := []any{
			map[string]any{"id": "u1", "kind": "user", "text": "Ship it? 🚀👍🏽", "time": "2026-11-02T09:00:00Z"},
			map[string]any{"id": "a1", "kind": "assistant", "text": "# Release 🎉\n\nShipped 🚀, the 🇯🇵 build too.\n\n- tests ✅ pass\n- 👩‍💻 reviewed\n\n`inline 😀 code` stays text.", "time": "2026-11-02T09:00:40Z"},
		}
		var chat map[string]any
		json.Unmarshal(fx.Chats["p2"], &chat)
		chat["page"] = map[string]any{"start": 0, "end": len(items), "items": items}
		fx.Chats["p2"], _ = json.Marshal(chat)
	}
	t.Cleanup(func() { hdcE2EFixture = nil })
	for _, dark := range []bool{false, true} {
		t.Run(map[bool]string{false: "light", true: "dark"}[dark], func(t *testing.T) {
			e := hdcE2ESetup(t, dark)
			tt := e.tt
			e.cur = "p2"
			tt.Frame()
			e.until(t, "p2 transcript", func() bool { return tt.HasText("Shipped 🚀, the 🇯🇵 build too.") })
			e.idle(800 * 1e6)
			shot(t, tt, map[bool]string{false: "hdc-twemoji-light", true: "hdc-twemoji-dark"}[dark])
		})
	}
}
