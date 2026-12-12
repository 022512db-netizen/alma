//go:build e2e

package app

// yetone/alma-releases#963: Claude Code waits on an AskUserQuestion that
// the chat does not hold yet; its last word is the person's message, a
// minute old, which read as at work, and the banner never came up.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestE2EHdcAskNotInChat(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "herdr", "testdata", "ask-screens", "cjk-56x47-core.ansi"))
	if err != nil {
		t.Fatal(err)
	}
	e := hdcPromptSetupWith(t, string(b), func(fx *hdcFixture) {
		items := []any{map[string]any{"id": "u1", "kind": "user", "text": "Ask me which phone it is.",
			"time": time.Now().Add(-time.Minute).UTC().Format(time.RFC3339)}}
		var chat map[string]any
		json.Unmarshal(fx.Chats["p2"], &chat)
		chat["page"] = map[string]any{"start": 0, "end": len(items), "items": items}
		fx.Chats["p2"], _ = json.Marshal(chat)
	})
	tt := e.tt
	e.until(t, "the transcript", func() bool { return tt.HasText("Ask me which phone it is.") })
	e.until(t, "the banner's choices", func() bool { return tt.HasText("iPhone/iPad，每次打开前几秒卡") })
	shot(t, tt, "hdc-ask-not-in-chat")
}
