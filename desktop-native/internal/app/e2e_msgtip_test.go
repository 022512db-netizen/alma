//go:build e2e

package app

import (
	"strings"
	"testing"
	"time"
)

// TestE2EMsgMoreTipGoes: the More button's tip goes as it is clicked and
// stays gone while its menu is open, the pointer still resting on the
// button; it showed under the menu (Discord: Been, on Windows).
func TestE2EMsgMoreTipGoes(t *testing.T) {
	// A long reply: its action bar rests above the composer, so the menu
	// opens upward, over where the tip shows, as on Been's screen.
	long := strings.Repeat("Another paragraph of the reply, long enough to fill the window. ", 4)
	body := strings.Repeat(long+"\\n\\n", 30)
	seed := `{"threads": [` + strings.ReplaceAll(strings.Replace(msgChromeSeed, "A second paragraph", body+"A second paragraph", 1), "{S}", "tip") + `]}`
	a, p, tt, _ := msgE2EStart(t, seed)
	defer a.Close()
	id := "msg-c-tip"
	a.openThread(id)
	p.until(t, id, 10*time.Second, tt, func() bool {
		ts := a.states[id]
		return ts != nil && ts.data != nil && len(ts.data.Messages) == 2
	})
	tt.Move(640, 20)
	tt.Advance(700 * time.Millisecond)
	para, ok := tt.Find("A second paragraph explains how the selection toolbar works in this chat window.")
	if !ok {
		t.Fatalf("paragraph not found; texts %q", tt.Texts())
	}
	tt.Move(para.X+20, para.Y+para.H/2)
	tt.Advance(400 * time.Millisecond)
	mores := tt.FindAll("More")
	if len(mores) == 0 {
		t.Fatal("no More button")
	}
	base := len(mores)
	m := mores[len(mores)-1]
	x, y := m.X+m.W/2, m.Y+m.H/2
	tt.Move(x, y)
	tt.Advance(400 * time.Millisecond)
	if n := len(tt.FindAll("More")); n <= base {
		t.Fatalf("the tip did not show on hover (%d labels, %d before)", n, base)
	}
	// A hand's click: down, held a few frames, up.
	tt.Press(x, y)
	for i := 0; i < 5; i++ {
		tt.Advance(16 * time.Millisecond)
	}
	tt.Release(x, y)
	for i := 0; i < 40; i++ {
		tt.Advance(16 * time.Millisecond)
		if i < 12 { // the tip's exit
			continue
		}
		if a.msgMenu == "" {
			t.Fatalf("frame %d: the menu closed", i)
		}
		if n := len(tt.FindAll("More")); n > base {
			t.Fatalf("frame %d: the tip shows with the menu open (%d labels, %d without it)", i, n, base)
		}
	}
	if mb, ok := tt.Find("Copy as Markdown"); !ok || mb.Y > y {
		t.Fatalf("the menu does not open upward (%v, %v)", mb, ok)
	}
	tt.Move(x+1, y)
	tt.Advance(400 * time.Millisecond)
	if n := len(tt.FindAll("More")); n > base {
		t.Fatalf("the tip came back as the pointer moved on the button with the menu open")
	}
}
