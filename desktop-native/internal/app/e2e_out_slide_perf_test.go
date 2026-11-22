//go:build e2e

package app

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// TestE2EOutPanelSlideCost opens and closes the Outputs panel next to a
// long chat and reports what the slide's frames cost against a still one.
func TestE2EOutPanelSlideCost(t *testing.T) {
	if os.Getenv("MYGO_PERF") == "" {
		t.Skip("MYGO_PERF not set")
	}
	hdcE2EFixture = func(fx *hdcFixture) {
		now := time.Now().UTC()
		var items []any
		para := strings.Repeat("下次检查在 15:44 左右，之后白天每 30 分钟查一次。The **plan** for this step with `inline code` and a [link](https://example.com). ", 4)
		for i := 0; i < slideTurns; i++ {
			ts := now.Add(time.Duration(i-60) * time.Minute).Format(time.RFC3339)
			items = append(items,
				map[string]any{"id": fmt.Sprintf("u%d", i), "kind": "user", "text": "WandAPI续费了吗？" + strings.Repeat(" 再确认一下。", i%5), "time": ts},
				map[string]any{"id": fmt.Sprintf("t%d", i), "kind": "tool", "time": ts, "tool": map[string]any{
					"id": fmt.Sprintf("t%d", i), "name": "Bash", "summary": "gh api", "done": true, "result": strings.Repeat("ok line\n", 20),
					"input": map[string]any{"command": "gh api repos/x/y"}}},
				map[string]any{"id": fmt.Sprintf("a%d", i), "kind": "assistant", "time": ts,
					"text": fmt.Sprintf("## 第 %d 次\n\n%s\n\n- **邮件：** %s\n- **Discord：** %s\n- **提醒：** %s\n\n%s", i, para, para[:200], para[:160], para[:240], para)})
		}
		var chat map[string]any
		json.Unmarshal(fx.Chats["p2"], &chat)
		chat["page"] = map[string]any{"start": 0, "end": len(items), "items": items}
		fx.Chats["p2"], _ = json.Marshal(chat)
	}
	t.Cleanup(func() { hdcE2EFixture = nil })
	e := hdcE2ESetup(t, true)
	tt := e.tt
	tt.SetRefreshRate(120)
	artPrefSet(hdcOutPref, false)
	e.cur = "p2"
	tt.Frame()
	e.until(t, "the chat", func() bool { return tt.HasText(fmt.Sprintf("第 %d 次", slideTurns-1)) })
	tt.Advance(time.Second)
	tt.Frame()

	// Run with MYGO_FRAME_STATS=all: the engine logs each frame, and a
	// MARK line ends each part.
	mark := func(name string) { fmt.Fprintln(os.Stderr, "MARK", name) }
	frames := func(name string, n int) {
		for i := 0; i < n; i++ {
			tt.Advance(time.Second / 120)
		}
		mark(name)
	}
	frames("still", 30)
	for k := 0; k < 3; k++ {
		for _, part := range []string{"open", "close"} {
			if err := tt.Click("Outputs and subtasks"); err != nil {
				t.Fatal(err)
			}
			mark("click")
			frames(part, 36)
		}
	}
}

// slideTurns is how many turns the chat has.
const slideTurns = 300
