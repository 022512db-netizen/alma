//go:build e2e

package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestE2EQcCompact: Quick Chat's compact list after two turns (at the end,
// scrolled up with the floater, hovering the floater) and the wrench's
// standalone tools panel; light and dark. Also the defaults QuickChat.tsx
// starts with: no tools (not Auto), the most recently used model, recorded
// in settings.chat.modelUsageHistory.
func TestE2EQcCompact(t *testing.T) {
	base := qwE2ESeed(t)
	p := &pump{ch: make(chan func(), 4096)}
	main := New()
	main.post = p.post
	main.Connect(base)
	defer main.Close()

	child := New()
	child.post = p.post
	child.qw.quick = true
	child.qw.parent = main
	child.sidebarShown = false
	main.qw.qc = &qwQc{app: child}
	tt := ui.NewTester(child.qwQcView, 600, 400)
	tt.SetScale(2)
	child.Connect(base)
	defer child.Close()
	p.until(t, "connect", 20*time.Second, tt, func() bool {
		return child.connected && main.connected && len(child.models) > 0 && child.settingsTree != nil
	})
	settle := func(d time.Duration) {
		end := time.Now().Add(d)
		for virt := time.Duration(0); time.Now().Before(end) || virt < d; virt += 8 * time.Millisecond {
			select {
			case fn := <-p.ch:
				fn()
			default:
			}
			tt.Advance(8 * time.Millisecond)
			tt.Frame()
		}
	}
	child.qwQcNewChat()
	settle(300 * time.Millisecond)
	if sel := child.cmp.tools[""]; sel == nil || sel.auto || len(sel.ids) != 0 {
		t.Errorf("tools default: %+v", sel)
	}
	if child.draftModel == "" {
		t.Fatal("no default model picked")
	}
	if _, ok := child.qwQcUsage()[child.draftModel]; !ok {
		t.Errorf("usage not recorded for %q: %v", child.draftModel, child.qwQcUsage())
	}
	if main.qwQuickChat() {
		t.Error("main window records usage")
	}

	waitTurns := func(n int) {
		p.until(t, "replies", 30*time.Second, tt, func() bool {
			ts := child.states[child.current]
			if child.current == "" || ts == nil || ts.data == nil || child.generating[child.current] {
				return false
			}
			k := 0
			for _, m := range ts.data.Messages {
				if m.Role() == "assistant" && messageText(&m) != "" {
					k++
				}
			}
			return k >= n
		})
	}
	// Through the composer, as the Quick Chat input submits.
	child.cmpSubmit("", "Hello there")
	waitTurns(1)
	child.cmpSubmit(child.current, "Hello there")
	waitTurns(2)
	settle(800 * time.Millisecond)
	ts := child.states[child.current]
	// selectedTools stays [] across the new thread (not Auto).
	if sel := child.cmpTools(child.current); sel.auto || len(sel.ids) != 0 {
		t.Errorf("thread tools: %+v", sel)
	}

	for _, scheme := range []string{"light", "dark"} {
		tt.SetDark(scheme == "dark")
		ts.list.FollowEnd = true
		ts.list.ScrollToEnd()
		tt.Move(1, 200)
		settle(500 * time.Millisecond)
		shot(t, tt, scheme+"-qc-long")
		if ts.list.AtEnd() && tt.HasText("Scroll to bottom") {
			t.Error("floater shown at the end")
		}
		tt.Scroll(300, 150, 0, -200)
		settle(500 * time.Millisecond)
		if ts.list.AtEnd() {
			t.Fatal("list did not scroll")
		}
		shot(t, tt, scheme+"-qc-scrolled")
		tt.Move(300, 287.5) // the floater
		settle(400 * time.Millisecond)
		shot(t, tt, scheme+"-qc-hover-floater")
		tt.Move(1, 200)
		settle(300 * time.Millisecond)
		tt.Move(60.5, 373.5) // the wrench
		settle(600 * time.Millisecond)
		shot(t, tt, scheme+"-qc-tools")
		if !child.cmp.capsP.open {
			t.Error("tools panel did not open on hover")
		}
		tt.Move(560, 200) // off the trigger and the popover
		settle(600 * time.Millisecond)
		if child.cmp.capsP.open {
			t.Error("tools panel stayed open")
		}
	}
	// The floater returns to the end.
	tt.SetDark(false)
	tt.Move(300, 150)
	tt.Scroll(300, 150, 0, -200)
	settle(400 * time.Millisecond)
	tt.ClickAt(300, 287.5)
	settle(800 * time.Millisecond)
	if !ts.list.AtEnd() {
		t.Error("floater click did not reach the end")
	}
}
