package app

import (
	"reflect"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// hdtFakeFullWin is a window going full screen at once, as on Windows: its
// events fire inside SetFullScreen.
type hdtFakeFullWin struct {
	full         bool
	sets         []bool
	enter, leave []func()
}

func (w *hdtFakeFullWin) IsFullScreen() bool { return w.full }
func (w *hdtFakeFullWin) SetFullScreen(v bool) {
	w.sets = append(w.sets, v)
	w.change(v)
}

// change is the window going full screen, or back, by itself (the green
// button, the View menu).
func (w *hdtFakeFullWin) change(v bool) {
	if w.full == v {
		return
	}
	w.full = v
	fns := w.leave
	if v {
		fns = w.enter
	}
	for _, fn := range fns {
		fn()
	}
}

func (w *hdtFakeFullWin) OnEnterFullScreen(fn func()) func() {
	w.enter = append(w.enter, fn)
	return func() {}
}

func (w *hdtFakeFullWin) OnLeaveFullScreen(fn func()) func() {
	w.leave = append(w.leave, fn)
	return func() {}
}

// hdtUseFullWin makes w every App's window for the test.
func hdtUseFullWin(t *testing.T, w *hdtFakeFullWin) {
	old := hdtFullWindow
	hdtFullWindow = func(*App) hdtFullWin { return w }
	t.Cleanup(func() { hdtFullWindow = old })
}

func TestHdtFullWindow(t *testing.T) {
	newApp := func() (*App, *hdtState) {
		a := &App{}
		t.Cleanup(func() { hdtMu.Lock(); delete(hdtStates, a); hdtMu.Unlock() })
		s := a.hdt()
		s.remotes["mini"] = &hdtRemoteState{}
		return a, s
	}

	t.Run("toggle", func(t *testing.T) {
		w := &hdtFakeFullWin{}
		hdtUseFullWin(t, w)
		a, s := newApp()
		a.hdtSetFull("mini", true)
		if s.full != "mini" || !w.full || !s.fullFocus {
			t.Fatalf("on: full %q, window %v, keys there %v", s.full, w.full, s.fullFocus)
		}
		a.hdtSetFull("mini", false)
		if s.full != "" || w.full || !s.remotes["mini"].focusReq {
			t.Fatalf("off: full %q, window %v", s.full, w.full)
		}
		if !reflect.DeepEqual(w.sets, []bool{true, false}) {
			t.Fatalf("the window was set %v", w.sets)
		}
	})

	t.Run("window already full screen stays so", func(t *testing.T) {
		w := &hdtFakeFullWin{full: true}
		hdtUseFullWin(t, w)
		a, s := newApp()
		a.hdtSetFull("mini", true)
		a.hdtSetFull("mini", false)
		if s.full != "" || !w.full || len(w.sets) != 0 {
			t.Fatalf("full %q, window %v, set %v", s.full, w.full, w.sets)
		}
	})

	t.Run("the window leaving takes it back", func(t *testing.T) {
		w := &hdtFakeFullWin{}
		hdtUseFullWin(t, w)
		a, s := newApp()
		a.hdtSetFull("mini", true)
		w.change(false) // the green button
		if s.full != "" {
			t.Fatalf("still full: %q", s.full)
		}
		if !reflect.DeepEqual(w.sets, []bool{true}) {
			t.Fatalf("the window was set %v", w.sets)
		}
		// Even when the window was full screen before.
		w.change(true)
		a.hdtSetFull("mini", true)
		w.change(false)
		if s.full != "" || s.fullKept {
			t.Fatalf("still full: %q kept %v", s.full, s.fullKept)
		}
	})

	t.Run("no window", func(t *testing.T) {
		old := hdtFullWindow
		hdtFullWindow = func(*App) hdtFullWin { return nil }
		defer func() { hdtFullWindow = old }()
		a, s := newApp()
		a.hdtSetFull("mini", true)
		a.hdtSetFull("mini", false)
		if s.full != "" {
			t.Fatalf("full %q", s.full)
		}
	})
}

// TestHdtFullKeysGoThere: Esc, F11 and typing reach the computer from the
// picture; none of them is Alma's (full screen has its own way out).
func TestHdtFullKeysGoThere(t *testing.T) {
	st := &hdtRemoteState{}
	drv := &hdtFakeDriver{}
	h := hdtRemoteInput(st, drv, 200, 100)
	for _, ev := range []ui.InputEvent{
		{Kind: ui.InputKeyDown, Key: ui.KeyEscape},
		{Kind: ui.InputKeyDown, Key: ui.KeyF11},
		{Kind: ui.InputText, Text: "a"},
	} {
		if !h(ev) {
			t.Errorf("%v %q was not taken", ev.Key, ev.Text)
		}
	}
	got := strings.ToLower(strings.Join(drv.sent, "|"))
	for _, want := range []string{"key escape", "key f11", "text a"} {
		if !strings.Contains(got, want) {
			t.Errorf("sent %q, want %q", drv.sent, want)
		}
	}
}
