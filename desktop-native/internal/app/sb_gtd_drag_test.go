package app

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// Discord (starryard): a conversation drags from Inbox to To Do or Done.
// Dragging, the empty statuses show too, to drop it on.
func TestSbGtdDragToStatus(t *testing.T) {
	a, _ := liveApp()
	now := time.Now().UTC().Format(time.RFC3339)
	a.threads = []api.Thread{
		{ID: "t1", Title: "Inbox chat", UpdatedAt: now},
		{ID: "t2", Title: "Todo chat", UpdatedAt: now, Metadata: json.RawMessage(`{"gtdStatus":"todo"}`)},
	}
	a.current = "t2"
	a.sidebarMode = "gtd"
	tt := ui.NewTester(a.View, 1200, 760)
	frames := func(n int) {
		for i := 0; i < n; i++ {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
	}
	frames(40)
	a.sb.gtdOpen = map[string]bool{"inbox": true, "todo": true, "done": true}
	a.sb.gtdRev++
	frames(20)
	find := func(s string) ui.Rect {
		t.Helper()
		for _, r := range tt.FindAll(s) {
			if r.X < 400 {
				return r
			}
		}
		t.Fatalf("no %q in the sidebar: %q", s, tt.Texts())
		return ui.Rect{}
	}
	status := func(id string) string { return sbThreadMeta(a.threadByID(id)).GtdStatus }
	if tt.HasText("Done") {
		t.Fatal("an empty Done shows before a drag")
	}
	drag := func(from string, to func() ui.Rect) {
		t.Helper()
		r := find(from)
		x, y := r.X+r.W/2, r.Y+r.H/2
		tt.Press(x, y)
		frames(1)
		for i := 1; i <= 6; i++ {
			tt.Move(x+float32(i)*2, y+float32(i)*2)
			frames(1)
		}
		frames(30) // the empty statuses come in
		d := to()
		tt.Move(d.X+d.W/2, d.Y+d.H/2)
		frames(4)
		tt.Release(d.X+d.W/2, d.Y+d.H/2)
		frames(10)
	}
	drag("Inbox chat", func() ui.Rect { return find("To Do") })
	if got := status("t1"); got != "todo" {
		t.Fatalf("dropped on To Do, the chat is %q", got)
	}
	drag("Inbox chat", func() ui.Rect { return find("Done") })
	if got := status("t1"); got != "done" {
		t.Fatalf("dropped on Done, the chat is %q", got)
	}
}
