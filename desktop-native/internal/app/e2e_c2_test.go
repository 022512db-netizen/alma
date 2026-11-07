//go:build e2e

package app

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// TestE2EC2NtStack: the macOS stack (MAX_VISIBLE 5) with two queued; a
// dismissed card makes room, the queue moves up and the stack re-packs.
func TestE2EC2NtStack(t *testing.T) {
	qwNtE2EReset(t)
	maxVis := qwNtMaxVisible
	qwNtMaxVisible = 5
	t.Cleanup(func() { qwNtMaxVisible = maxVis })
	a := New()
	tt := ui.NewTester(qwNtE2EBackdrop(a), qwNtPanelW, 760)
	tt.SetScale(2)
	for _, scheme := range []string{"light", "dark"} {
		qwNt = qwNtManager{}
		tt.SetDark(scheme == "dark")
		tt.Move(2, 750)
		for i := 0; i < 7; i++ {
			a.qwNtNotify(qwNtNotification{Title: "Card " + string(rune('A'+i)), Message: "Stacked notification body", Sticky: true})
		}
		tt.Frame()
		tt.Advance(700 * time.Millisecond)
		shot(t, tt, scheme+"-c2-nt-stack")
		if len(qwNt.visible) != 5 || len(qwNt.queue) != 2 {
			t.Fatalf("visible %d queue %d, want 5/2", len(qwNt.visible), len(qwNt.queue))
		}
		ra, okA := tt.Find("Card A")
		rb, okB := tt.Find("Card B")
		if !okA || !okB || rb.Y <= ra.Y+40 {
			t.Errorf("cards not stacked: A %v B %v", ra, rb)
		}
		a.qwNtDismiss(qwNt.visible[1], 0)
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
		tt.Advance(time.Second)
		if len(qwNt.visible) != 5 || len(qwNt.queue) != 1 {
			t.Errorf("after dismiss: visible %d queue %d, want 5/1", len(qwNt.visible), len(qwNt.queue))
		}
		for j, it := range qwNt.visible {
			if it.index != j {
				t.Errorf("card %d has index %d", j, it.index)
			}
		}
		if tt.HasText("Card B") || !tt.HasText("Card F") {
			t.Errorf("re-pack texts: %v", tt.Texts())
		}
		rc, _ := tt.Find("Card C")
		if rc.Y > rb.Y+2 {
			t.Errorf("card C did not slide up into B's place: %v vs %v", rc, rb)
		}
		shot(t, tt, scheme+"-c2-nt-repacked")
	}
}

// TestE2EC2Toast: the scratch-expiry toast is keyed (a second warning
// updates it, not a second toast), a minute long, closable.
func TestE2EC2Toast(t *testing.T) {
	a := New()
	tt := ui.NewTester(a.View, 1280, 800)
	tt.SetScale(2)
	ev := func(label string) api.Event {
		b, _ := json.Marshal(map[string]any{"id": "s1", "label": label})
		return api.Event{Type: "scratch_ref_expiring", Data: b}
	}
	for _, scheme := range []string{"light", "dark"} {
		a.toasts = nil
		tt.SetDark(scheme == "dark")
		a.c2ScratchExpiring(ev("draft"))
		tt.Frame()
		tt.Advance(600 * time.Millisecond)
		a.c2ScratchExpiring(ev("draft v2"))
		tt.Advance(300 * time.Millisecond)
		live := 0
		for _, it := range a.toasts {
			if it.removed.IsZero() {
				live++
			}
		}
		if live != 1 {
			t.Fatalf("%d live toasts, want 1", live)
		}
		if it := a.toasts[0]; !it.c2Close || it.left < 50*time.Second || !strings.Contains(it.title, "draft v2") {
			t.Errorf("toast = %+v", *it)
		}
		shot(t, tt, scheme+"-c2-toast")
		r, ok := tt.Find("Close toast")
		if !ok {
			t.Fatalf("no close button: %v", tt.Texts())
		}
		tt.Move(r.X+r.W/2, r.Y+r.H/2)
		tt.Advance(200 * time.Millisecond)
		shot(t, tt, scheme+"-c2-toast-close-hover")
		tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
		tt.Advance(time.Second)
		for _, it := range a.toasts {
			if it.c2Key != "" && it.removed.IsZero() {
				t.Errorf("close did not dismiss")
			}
		}
		tt.Move(5, 5)
	}
}

// TestE2EC2Units: the time-clue per-range cache, prompt-app runner
// title/key/shortcut/error, Quick Chat placeholders and filters, the
// reply-notification focus check.
func TestE2EC2Units(t *testing.T) {
	a := New()
	// Time clues: a range switch shows its own rows (none yet), not the
	// previous range's; an error shows even over data.
	d1 := &api.PjClueResult{}
	st := &pjCluesState{}
	a.c2CluesSwap(st, "k1")
	a.c2CluesDone("k1", d1, nil)
	st.data = d1
	a.c2CluesSwap(st, "k2")
	if st.data != nil || st.failed {
		t.Errorf("k2 shows k1's data: %+v", st)
	}
	a.c2CluesDone("k2", nil, errors.New("boom"))
	a.c2CluesSwap(st, "k1")
	if st.data != d1 || st.failed {
		t.Errorf("k1 not restored: %+v", st)
	}
	a.c2CluesSwap(st, "k2")
	if !st.failed {
		t.Errorf("k2 error lost")
	}

	// Prompt apps.
	icon := "🚀"
	if got := c2PaRunnerTitle(&api.QwPaApp{Name: "Translate", Icon: &icon}); got != "🚀 Translate - Alma" {
		t.Errorf("title %q", got)
	}
	if got := c2PaRunnerTitle(&api.QwPaApp{Name: "Notes"}); got != "📝 Notes - Alma" {
		t.Errorf("title %q", got)
	}
	if k1, k2 := c2PaRunnerKey("x"), c2PaRunnerKey("x"); k1 == k2 || !strings.HasPrefix(k1, "x-") {
		t.Errorf("runner keys %q %q", k1, k2)
	}
	sc := "CommandOrControl+Shift+K"
	if c2PaKeepShortcut("p1", sc) {
		t.Errorf("unsaved disabled app keeps its shortcut")
	}
	c2PaMarkSaved(&api.QwPaApp{ID: "p1", Shortcut: &sc})
	if !c2PaKeepShortcut("p1", sc) {
		t.Errorf("saved disabled app lost its shortcut")
	}
	c2PaMarkSaved(&api.QwPaApp{ID: "p1"})
	if c2PaKeepShortcut("p1", sc) {
		t.Errorf("cleared shortcut kept")
	}
	a.c2PaErrorWindow()
	if a.c2().paErrors != 1 {
		t.Errorf("error state not raised")
	}

	// Quick Chat.
	if a.c2QcPlaceholder() != "" || c2QcFilters(a) != nil {
		t.Errorf("main window takes Quick Chat's placeholder/filters")
	}
	a.qw.quick = true
	if got := a.c2QcPlaceholder(); !strings.HasPrefix(got, "No models available") {
		t.Errorf("no-model placeholder %q", got)
	}
	if f := c2QcFilters(a); len(f) != 1 || !strings.Contains(strings.Join(f[0].Extensions, ","), "pdf") {
		t.Errorf("filters %v", f)
	}
	a.qw.quick = false

	// Reply notification: a headless window is never "focused on it".
	a.current = "t1"
	if c2FocusedShowsThread(a, "t1") {
		t.Errorf("headless counts as focused")
	}
}
