package app

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// Jumping to a quoted message glides straight to it: the row moves from
// where it was to the top of the list (or as near as the end lets it) and
// never heads the other way first, then snaps (Discord: Wakkana — a row
// already on screen slid down to the middle, then flashed to the top).
func TestCzJumpGlidesStraight(t *testing.T) {
	for _, target := range []int{8, 30, 35, 36} {
		a, ts := liveApp()
		ms := ltMsgs(0, 40)
		for i := range ms {
			ms[i].Message.Parts[0].Text = fmt.Sprintf("message %d", i) + strings.Repeat(" lorem ipsum dolor sit amet", 10+(i*7)%40)
		}
		ts.data.Messages = ms
		tt := ui.NewTester(a.View, 1200, 800)
		for range 5 {
			tt.Frame()
		}
		key := ms[target].Message.Parts[0].Text
		a.czScrollToRow(ts, target)
		var ys []float32
		for range 90 {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
			time.Sleep(16 * time.Millisecond)
			if r, ok := tt.Find(key); ok {
				ys = append(ys, r.Y)
			}
		}
		if len(ys) < 2 || a.czGlideOf(ts) != nil {
			t.Fatalf("row %d: glide did not settle (seen %d frames)", target, len(ys))
		}
		end := ys[len(ys)-1]
		if end > 120 {
			t.Fatalf("row %d ended at y=%.0f, not at the top", target, end)
		}
		// Monotonic toward the end: no frame further from the end than the
		// frame before it.
		for i := 1; i < len(ys); i++ {
			if d0, d1 := czAbs(ys[i-1]-end), czAbs(ys[i]-end); d1 > d0+2 {
				t.Fatalf("row %d moved away from where it lands: %v", target, ys)
			}
		}
	}
}

// Alma's quote of your own message shows your words under the bar with no
// name over them; a quote of Alma's keeps its name (Discord: Wakkana).
func TestN3aQuoteOfYoursHasNoName(t *testing.T) {
	for _, role := range []string{"user", "assistant"} {
		a, ts := liveApp()
		ms := ltMsgs(0, 4)
		ms[0].Message.Parts[0].Text = "first quoted words"
		ms[3].Metadata.Extra = map[string]json.RawMessage{"replyTo": json.RawMessage(`{"messageId":"m0","threadId":"t1","role":"` + role + `","excerpt":"first quoted words"}`)}
		ts.data.Messages = ms
		tt := ui.NewTester(a.View, 1200, 800)
		for range 3 {
			tt.Frame()
		}
		if n := len(tt.FindAll("first quoted words")); n < 2 {
			t.Fatalf("%s: quote not shown (%d)", role, n)
		}
		name := false
		for _, s := range tt.Texts() {
			name = name || s == "You" || s == "你"
		}
		if role == "user" && name {
			t.Fatalf("a quote of your message carries a name: %v", tt.Texts())
		}
		if role == "assistant" && len(tt.FindAll("Alma")) == 0 {
			t.Fatalf("a quote of Alma's lost its name: %v", tt.Texts())
		}
	}
}
