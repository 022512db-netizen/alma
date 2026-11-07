//go:build e2e

package app

// The Task card's pinned header (ts_task.go, Sticky in mygo).
// $S/tsref/ts-ref.mjs shoots the Electron side.

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

func tsSeed() string {
	var long, tail []string
	for i := 1; i <= 36; i++ {
		long = append(long, fmt.Sprintf("%d. Checked `src/components/Panel%d.tsx`: the header padding matches the design tokens.", i, i))
	}
	tail = append(tail, "All 36 panels match the tokens.")
	for i := 1; i <= 14; i++ {
		tail = append(tail, fmt.Sprintf("Note %d: the spacing scale stays consistent across light and dark themes, so no follow-up is needed for this panel group.", i))
	}
	intro := "I will audit every panel component for header spacing. This walks the whole components folder and compares each header against the design tokens.\n\nThe audit runs as a subagent so the main thread stays responsive.\n\nHere is what it found:"
	threads := []any{
		msgToolsThread("ts-sticky", "Audit every panel header.", []map[string]any{
			{"type": "text", "state": "done", "text": intro},
			{"type": "tool-Task", "toolCallId": "ts-call-long", "state": "output-available",
				"input":  map[string]any{"description": "Audit all panel headers", "agent_id": "explorer", "prompt": "audit"},
				"output": map[string]any{"result": strings.Join(long, "\n"), "taskId": "ts-t1"}},
			{"type": "text", "state": "done", "text": strings.Join(tail, "\n\n")},
		}),
	}
	b, _ := json.Marshal(map[string]any{"threads": threads})
	return string(b)
}

// TestE2ETsTaskSticky opens a long Task card, scrolls the chat so the
// card's top is above the view (the header pins to the top), then closes
// it from the pinned header, which stays in sight.
func TestE2ETsTaskSticky(t *testing.T) {
	a, p, tt, _ := msgE2EStart(t, tsSeed())
	defer a.Close()
	const title = "Audit all panel headers"
	for _, scheme := range []string{"light", "dark"} {
		a.themeSetting = scheme
		tt.SetDark(scheme == "dark")
		a.msgUI = msgUIState{}
		a.openThread("ts-sticky")
		p.until(t, "ts-sticky", 10*time.Second, tt, func() bool {
			ts := a.states["ts-sticky"]
			return ts != nil && ts.data != nil && len(ts.data.Messages) == 2 && tt.HasText(title)
		})
		tt.Move(640, 20)
		tt.Advance(800 * time.Millisecond)
		if err := tt.Click(title); err != nil {
			t.Fatal(err)
		}
		tt.Advance(800 * time.Millisecond)
		ts := a.states["ts-sticky"]
		ts.list.ScrollToEnd()
		tt.Move(640, 20)
		tt.Advance(600 * time.Millisecond)
		shot(t, tt, scheme+"-ts-open")
		r0, _ := tt.Find(title)

		// As the Electron ref: 240.9 up from the end.
		ts.list.ScrollBy(-240.9)
		tt.Frame()
		tt.Advance(600 * time.Millisecond)
		shot(t, tt, scheme+"-ts-pinned")
		r1, ok := tt.Find(title)
		if !ok {
			t.Fatalf("%s: header gone after scrolling", scheme)
		}
		t.Logf("%s: header y at end %.1f, scrolled %.1f", scheme, r0.Y, r1.Y)
		if r1.Y > 80 {
			t.Errorf("%s: header not pinned: y %.1f", scheme, r1.Y)
		}

		// Close from the pinned header: it stays in sight, the card closed.
		if err := tt.Click(title); err != nil {
			t.Fatal(err)
		}
		tt.Advance(700 * time.Millisecond)
		tt.Move(640, 20)
		tt.Advance(300 * time.Millisecond)
		shot(t, tt, scheme+"-ts-collapsed")
		r2, ok := tt.Find(title)
		if !ok || r2.Y < 40 || r2.Y > 800 {
			t.Errorf("%s: header out of sight after closing: %v %v", scheme, r2, ok)
		}
		if tt.HasText("Panel30.tsx") {
			t.Errorf("%s: card still open", scheme)
		}
		t.Logf("%s: header y after closing %.1f", scheme, r2.Y)
		s := a.msgTools()
		for k := range s.open {
			delete(s.open, k)
		}
		for k := range s.taskSet {
			delete(s.taskSet, k)
		}
	}
}
