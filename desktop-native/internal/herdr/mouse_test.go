package herdr

import "testing"

func TestMouseInput(t *testing.T) {
	sgr := TerminalMouse{Tracking: "drag", SGR: true}
	legacy := TerminalMouse{Tracking: "press"}
	none := MouseMods{}
	for _, c := range []struct {
		got, want string
	}{
		{MouseInput(sgr, MousePress, 0, 12, 3, none), "\x1b[<0;12;3M"},
		{MouseInput(sgr, MouseRelease, 0, 12, 3, none), "\x1b[<0;12;3m"},
		{MouseInput(sgr, MousePress, 2, 1, 1, MouseMods{Ctrl: true}), "\x1b[<18;1;1M"},
		{MouseInput(sgr, MouseMove, 0, 40, 5, none), "\x1b[<32;40;5M"},
		{MouseInput(sgr, MouseMove, -1, 40, 5, none), ""},
		{MouseInput(TerminalMouse{Tracking: "press", SGR: true}, MouseMove, 0, 40, 5, none), ""},
		{MouseInput(TerminalMouse{Tracking: "any", SGR: true}, MouseMove, -1, 40, 5, none), "\x1b[<35;40;5M"},
		{MouseInput(legacy, MousePress, 0, 1, 1, none), "\x1b[M !!"},
		{MouseInput(legacy, MouseRelease, 0, 1, 1, none), "\x1b[M#!!"},
		{MouseInput(legacy, MousePress, 0, 300, 1, none), ""},
	} {
		if c.got != c.want {
			t.Errorf("got %q, want %q", c.got, c.want)
		}
	}
}

func TestMouseFrom(t *testing.T) {
	if m := MouseFrom(map[string]any{"tracking": "drag", "sgr": true}); m == nil || *m != (TerminalMouse{"drag", true}) {
		t.Fatalf("drag: %v", m)
	}
	if MouseFrom(map[string]any{"tracking": "nope"}) != nil || MouseFrom(nil) != nil {
		t.Fatal("bad mouse taken")
	}
}

func TestFeedTakesMouse(t *testing.T) {
	f := &ScreenFeed{}
	s := "hi"
	f.apply(&s, -1, -1, nil, map[string]any{"tracking": "any", "sgr": true})
	if m := f.State().Mouse; m == nil || m.Tracking != "any" {
		t.Fatalf("mouse: %v", m)
	}
	v := f.State().Version
	f.apply(&s, -1, -1, nil, nil)
	if f.State().Mouse != nil || f.State().Version == v {
		t.Fatal("a read with no mouse turns it off, as a change")
	}
}

func TestFeedTakesAlt(t *testing.T) {
	f := &ScreenFeed{}
	s := "hi"
	f.apply(&s, -1, -1, nil, nil, true)
	if !f.State().Alt {
		t.Fatal("alt read")
	}
	v := f.State().Version
	f.apply(&s, -1, -1, nil, nil)
	if f.State().Alt || f.State().Version == v {
		t.Fatal("a read without alt leaves the alternate screen, as a change")
	}
	if pushAlt(map[string]any{"read": map[string]any{"alt": true}}) != true {
		t.Fatal("push alt")
	}
}
