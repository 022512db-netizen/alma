package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// Dragging a header edge widens the column; a double click gives it back
// its automatic width.
func TestUx24XlCols(t *testing.T) {
	a := New()
	s := &artState{}
	s.files.view = artFileView{path: "a.csv", kind: artKindText,
		content: &api.ArtFileContent{Content: "name,price\nWidget,3\n"}}
	p := theme.Light()
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Width(900).Height(400).Children(func() { a.ux23CsvView(c, p, s) })
	}, 900, 400)
	tt.Frame()
	tt.Frame()
	sh := s.files.csv.pv.xl.sheets[0]
	g := azXlSheetGeom(sh)
	w0 := g.xs[1] - g.xs[0]
	r, ok := tt.Find("name")
	if !ok {
		t.Fatal("no header cell")
	}
	// The cell box spans the column; its right edge is the handle.
	ex, ey := r.X+w0, r.Y+r.H/2
	tt.Press(ex, ey)
	for i := 1; i <= 8; i++ {
		tt.Move(ex+float32(i)*10, ey)
		tt.Frame()
	}
	tt.Release(ex+80, ey)
	tt.Frame()
	tt.Frame()
	if w := g.xs[1] - g.xs[0]; w < w0+60 {
		t.Fatalf("dragged 80 right, the column went %v → %v", w0, w)
	}
	sh.colW.reset(0)
	tt.Frame()
	if w := g.xs[1] - g.xs[0]; w != w0 {
		t.Fatalf("reset width %v, want %v", w, w0)
	}
}
