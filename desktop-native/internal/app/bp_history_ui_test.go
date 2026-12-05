package app

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// The address bar lists the recent pages as it takes the focus, narrows
// them as an address is typed, and ↓ Enter opens one (Discord: EC).
func TestBpHistoryAddressBar(t *testing.T) {
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "prefs.json"))
	saved := bpHist
	defer func() { bpHist = saved }()
	bpHist = bpHistoryState{loaded: true, list: []bpVisit{
		{URL: "https://news.ycombinator.com/", Title: "Hacker News"},
		{URL: "https://www.google.com/", Title: "Google"},
		{URL: "https://github.com/yetone/alma", Title: "yetone/alma"},
	}}
	a, _ := liveApp()
	tt := ui.NewTester(a.View, 1300, 800)
	frames := func() {
		for i := 0; i < 3; i++ {
			tt.Advance(100 * time.Millisecond)
			tt.Frame()
		}
	}
	frames()
	s := a.artS()
	s.wsID, s.threadID = "w1", a.current
	tt.Key(ui.Cmd|ui.Shift, ui.KeyJ)
	frames()
	for i := 0; i < 3 && !a.f6.inDock; i++ {
		tt.Key(0, ui.KeyF6)
		frames()
	}
	tt.Key(ui.Cmd, ui.KeyL)
	frames()
	if !a.bpS().addrFocused {
		t.Fatal("⌘L did not focus the address bar")
	}
	if !bpHist.open || len(bpHist.rows) != 3 || !tt.HasText("Hacker News") {
		t.Fatalf("on focus: open %v rows %d", bpHist.open, len(bpHist.rows))
	}
	if dir := os.Getenv("BP_HISTORY_SHOT"); dir != "" {
		var buf bytes.Buffer
		_ = png.Encode(&buf, tt.Image())
		_ = os.WriteFile(filepath.Join(dir, "bp-history.png"), buf.Bytes(), 0o644)
	}
	tt.Type("goo")
	frames()
	if len(bpHist.rows) != 1 || bpHist.rows[0].URL != "https://www.google.com/" || tt.HasText("Hacker News") {
		t.Fatalf("goo: rows %+v", bpHist.rows)
	}
	tt.Key(0, ui.KeyDown)
	frames()
	if bpHist.sel != 0 {
		t.Fatalf("↓: sel %d", bpHist.sel)
	}
	tt.Key(0, ui.KeyEnter)
	frames()
	w := a.bpWorkspace(s.wsID)
	if u := w.activeTab().url; u != "https://www.google.com/" {
		t.Fatalf("Enter opened %q", u)
	}
	if bpHist.open || tt.HasText("Hacker News") {
		t.Fatal("the list stayed open")
	}
	// Esc closes the list and leaves the address as typed.
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("hac")
	frames()
	if !bpHist.open {
		t.Fatalf("typing did not open the list: focused %v query %q", a.bpS().addrFocused, bpHist.query)
	}
	tt.Key(0, ui.KeyEscape)
	frames()
	if bpHist.open {
		t.Fatalf("Esc left the list open: focused %v query %q addr %q", a.bpS().addrFocused, bpHist.query, a.bpS().addr)
	}
}
