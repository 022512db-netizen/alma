package app

import (
	"image/png"
	"os"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// Discord (Alex, on omarchy): with the sidebar open, the toggle, back and
// forward keep the window's top left, and search and new chat sit at the
// sidebar's right edge; closed, the five are one group again.
func TestAlexOmarchyClusterSplit(t *testing.T) {
	defer func(g string) { gwmGOOS = g }(gwmGOOS)
	gwmGOOS = "linux"
	a, _ := liveApp()
	tt := ui.NewTester(a.View, 1200, 760)
	settle := func() {
		for range 4 {
			tt.Advance(200 * time.Millisecond)
			tt.Frame()
		}
	}
	settle()
	find := func(l string) ui.Rect {
		t.Helper()
		r, ok := tt.Find(l)
		if !ok {
			t.Fatalf("no %q; texts %q", l, tt.Texts())
		}
		return r
	}
	save := func(name string) {
		if dir := os.Getenv("ALMA_ALEX_SHOTS"); dir != "" {
			if f, err := os.Create(dir + "/" + name + ".png"); err == nil {
				_ = png.Encode(f, tt.Image())
				f.Close()
			}
		}
	}
	tog, fwd := find("Collapse Sidebar"), find(a.cvNavLabel(false))
	search, pen := find("Search"), find("New Chat")
	save("omarchy-open")
	if tog.X > 20 {
		t.Fatalf("open: the toggle at x %v, not at the window's left", tog.X)
	}
	if want := a.sb.width - sbClusterEndPad; pen.X+pen.W < want-1 || pen.X+pen.W > want+1 {
		t.Fatalf("open: the pen ends at %v, want the sidebar's rows' edge %v", pen.X+pen.W, want)
	}
	if search.X-(fwd.X+fwd.W) < 40 {
		t.Fatalf("open: search (x %v) still next to forward (ends %v)", search.X, fwd.X+fwd.W)
	}
	a.sidebarShown = false
	settle()
	fwd, search = find(a.cvNavLabel(false)), find("Search")
	save("omarchy-closed")
	if d := search.X - (fwd.X + fwd.W); d > sbClusterGap+0.5 {
		t.Fatalf("closed: search %v past forward, want one group", d)
	}
}
