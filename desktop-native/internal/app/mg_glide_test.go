package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// The selection is one shape that slides from row to row (magpie's
// .nav-hl): pressing another row sets it off at once, it is between the two
// rows part way, and it lands on the new row; the rows draw no ground.
func TestNavGlideSlidesBetweenRows(t *testing.T) {
	var g navGlide
	g.wash = true
	cur := 0
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Size(200, 200).Background(ui.Hex("#ffffff")).Children(func() {
			g.begin(paletteLight, 6)
			list := ui.Column(c.Key("l")).Width(200)
			list.Children(func() {
				for i := 0; i < 4; i++ {
					r := ui.ButtonBase(c.Key(i)).Height(30).Width(200)
					r.Children(func() {})
					if under := g.row(r, i == cur); under && i != cur && !r.Pressed() {
						t.Errorf("row %d reported under the shape", i)
					}
					if r.Clicked() {
						cur = i
					}
				}
			})
			g.end(list)
		})
	}, 200, 200)
	step := func(n int) {
		for i := 0; i < n; i++ {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
	}
	shaded := func(y int) bool {
		r, _, _, _ := tt.Image().At(100, y).RGBA()
		return r>>8 < 250
	}
	step(3)
	if !shaded(15) || shaded(105) {
		t.Fatalf("first frames: the shape should sit on row 0 at once (row0 %v, row3 %v)", shaded(15), shaded(105))
	}
	tt.Press(100, 105)
	step(6) // ~100ms of .3s
	if shaded(15) && shaded(105) {
		t.Fatal("mid-slide the shape covers both rows: it jumped or grew")
	}
	if !shaded(45) && !shaded(75) {
		t.Fatal("mid-slide the shape is not between the rows: it did not slide")
	}
	tt.Release(100, 105)
	step(30)
	if cur != 3 {
		t.Fatalf("click did not reach row 3 (cur %d)", cur)
	}
	if shaded(15) || !shaded(105) {
		t.Fatalf("after the slide the shape should be on row 3 alone (row0 %v, row3 %v)", shaded(15), shaded(105))
	}
}
