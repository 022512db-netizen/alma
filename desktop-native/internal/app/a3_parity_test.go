package app

import "testing"

func a3Line(s string) *vtLine {
	l := &vtLine{}
	for _, r := range s {
		l.Cells = append(l.Cells, vtCell{R: r, W: 1})
	}
	return l
}

func TestA3TermURLAt(t *testing.T) {
	line := `see https://example.com/a?b=1). and "http://x.io" end`
	cases := []struct {
		col  int
		want string
	}{
		{0, ""},
		{6, "https://example.com/a?b=1"},
		{20, "https://example.com/a?b=1"},
		{29, ""}, // the trailing ")" is not part of the link
		{38, "http://x.io"},
		{50, ""},
	}
	for _, c := range cases {
		if got := artA3TermURLAt(a3Line(line), c.col); got != c.want {
			t.Errorf("col %d (%q): got %q, want %q", c.col, line[c.col:c.col+1], got, c.want)
		}
	}
	if got := artA3TermURLAt(a3Line("x https:// y"), 4); got != "" {
		t.Errorf("bare scheme: %q", got)
	}
	if got := artA3TermURLAt(nil, 0); got != "" {
		t.Errorf("nil line: %q", got)
	}
}

func TestA3PopupURLOK(t *testing.T) {
	for u, want := range map[string]bool{
		"https://a.b": true, "HTTP://a.b": true, "file:///tmp/x.html": true,
		"about:blank": false, "": false, "javascript:alert(1)": false, "mailto:x@y": false, "alma://team": false,
	} {
		if bpPopupURLOK(u) != want {
			t.Errorf("%q: want %v", u, want)
		}
	}
}

func TestA3TabTip(t *testing.T) {
	a := New()
	if got := a.bpTabTip(&bpTab{origin: "agent", url: "https://x.io"}, "X"); got != "Opened by agent · https://x.io" {
		t.Errorf("agent tab: %q", got)
	}
	if got := a.bpTabTip(&bpTab{}, "New tab"); got != "New tab" {
		t.Errorf("blank tab: %q", got)
	}
}

func TestA3SurfaceRoute(t *testing.T) {
	for in, want := range map[string]string{"/chat/t1": "t1", "/date/2026-01-01": "/date/2026-01-01", "/team": "/team"} {
		if got := artA3Route(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string][2]string{
		"/chat/t1":            {"t1", ""},
		"/chat/t1#msg-m2":     {"t1", "m2"},
		"/chat/t1?message=m3": {"t1", "m3"},
		"/chat/t%201#msg-m4":  {"t 1", "m4"},
	} {
		th, msg, ok := artA3ChatRoute(in)
		if !ok || th != want[0] || msg != want[1] {
			t.Errorf("%q: got %q %q %v, want %q %q", in, th, msg, ok, want[0], want[1])
		}
	}
	if _, _, ok := artA3ChatRoute("/team"); ok {
		t.Error("/team is not a chat route")
	}
	if artMentionSurfaceHook == nil {
		t.Fatal("artMentionSurfaceHook is not registered")
	}
}

func TestA3TeamScrollMemory(t *testing.T) {
	defer func() { cvTeamScrollMem = map[string]float32{} }()
	cvTeamScrollMem = map[string]float32{}
	if cvTeamScrollRecall("c1") != -1 {
		t.Fatal("an unseen channel starts at the bottom")
	}
	st := &cvTeamState{shown: "c1", restoreY: -1}
	st.scroll.MaxY, st.scroll.Y = 500, 120
	cvTeamScrollRemember(st)
	if cvTeamScrollMem["c1"] != 120 {
		t.Fatalf("remembered %v", cvTeamScrollMem["c1"])
	}
	st.pinned = true
	cvTeamScrollRemember(st)
	if cvTeamScrollMem["c1"] != -1 {
		t.Fatal("a pinned reader is remembered as bottom")
	}
	// Restore waits for layout, clamps, and a jump target cancels it.
	st = &cvTeamState{shown: "c2", restoreY: 900}
	cvTeamScrollRestore(st)
	if st.restoreY != 900 {
		t.Fatal("restored before layout")
	}
	st.scroll.MaxY = 400
	cvTeamScrollRestore(st)
	if st.scroll.Y != 400 || st.restoreY != -1 || !st.pinned {
		t.Fatalf("clamp: y=%v restore=%v pinned=%v", st.scroll.Y, st.restoreY, st.pinned)
	}
	st = &cvTeamState{shown: "c3", restoreY: 50, highlight: "m1"}
	st.scroll.MaxY = 400
	cvTeamScrollRestore(st)
	if st.scroll.Y != 0 || st.restoreY != -1 {
		t.Fatal("a highlight must win over the memory")
	}
}

func TestA3TeamScrollWheelUpUnpins(t *testing.T) {
	st := &cvTeamState{pinned: true}
	st.scroll.MaxY = 600
	st.scroll.Y = 580 // 20px above bottom, inside the 48px pin slack
	// An upward mouse wheel notch inside the 48px slack must unpin and NOT snap back to MaxFloat32.
	cvTeamUpdatePin(st, true, true)
	if st.pinned || !st.wheelLeft || st.scroll.Y != 580 {
		t.Fatalf("after wheel up: pinned=%v wheelLeft=%v y=%v", st.pinned, st.wheelLeft, st.scroll.Y)
	}
	// Subsequent frame after wheel settles still above bottom must remain unpinned.
	cvTeamUpdatePin(st, false, false)
	if st.pinned || !st.wheelLeft || st.scroll.Y != 580 {
		t.Fatalf("after wheel settle: pinned=%v wheelLeft=%v y=%v", st.pinned, st.wheelLeft, st.scroll.Y)
	}
	// Reaching the very bottom again re-enables bottom pinning.
	st.scroll.Y = 600
	cvTeamUpdatePin(st, false, false)
	if !st.pinned || st.wheelLeft {
		t.Fatalf("at bottom again: pinned=%v wheelLeft=%v", st.pinned, st.wheelLeft)
	}
}

func TestA3TeamHooks(t *testing.T) {
	if palHooks["open-team"] == nil || palTeamJoin == nil {
		t.Fatal("Team entry points are not registered")
	}
}

func TestA3AnnotateRemoveNoRedo(t *testing.T) {
	an := &gwAnno{regions: []*gwRegion{{id: 1}, {id: 2}}}
	an.remove(1)
	if len(an.regions) != 1 || len(an.redo) != 0 {
		t.Fatalf("regions=%d redo=%d", len(an.regions), len(an.redo))
	}
	if got := gwAnnoT(&gwAnno{herdr: true}, "h", "herdr", "k", "thread"); got != "herdr" {
		t.Errorf("herdr wording: %q", got)
	}
	if got := gwAnnoT(&gwAnno{}, "h", "herdr", "k", "thread"); got != "thread" {
		t.Errorf("thread wording: %q", got)
	}
}

func TestA3QuickChatFocusOnce(t *testing.T) {
	a := New()
	a.qw.quick, a.qw.focus = true, true
	if !a.qwQcTakeFocus() || a.qwQcTakeFocus() {
		t.Fatal("the focus request is taken exactly once")
	}
	m := New()
	m.qw.focus = true
	if m.qwQcTakeFocus() {
		t.Fatal("the main window's composer never takes the Quick Chat focus")
	}
}
