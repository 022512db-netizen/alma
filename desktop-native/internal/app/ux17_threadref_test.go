package app

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// ⌘⌥C copies the open thread as a reference, which a composer shows as
// the thread's chip.
func TestUx17CopyThreadRef(t *testing.T) {
	t.Setenv("ALMA_NATIVE_PREFS", filepath.Join(t.TempDir(), "prefs.json"))
	t.Setenv("ALMA_DATA_DIR", t.TempDir())
	a, _ := liveApp()
	a.threads[0].Title = "Fix [the] build (CI)"
	tt := ui.NewTester(a.View, 1100, 760)
	for i := 0; i < 3; i++ {
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
	tt.Key(ui.Cmd|ui.Alt, ui.KeyC)
	for i := 0; i < 3; i++ {
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
	want := "@[Fix the build CI](alma://thread/t1)"
	if got := tt.Clipboard(); got != want {
		t.Fatalf("clipboard = %q, want %q", got, want)
	}
	segs := cmpRefSegments("see "+want, nil, nil)
	if len(segs) != 1 || !segs[0].inline || segs[0].tok.kind != "thread" || segs[0].tok.label != "Fix the build CI" {
		t.Fatalf("not a chip: %+v", segs)
	}
}
