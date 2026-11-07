package app

import (
	"strconv"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestHdsItemMotion checks ITEM: a row fades in on ENTER (220ms) and out on
// LEAVE (140ms), while the rows below close ranks on SPRING (0.35s).
func TestHdsItemMotion(t *testing.T) {
	show := false
	view := func(c *ui.Context) {
		ui.Column(c).Width(400).Height(400).Background(ui.RGB(255, 255, 255)).Children(func() {
			if show {
				ui.Box(c.Key("a")).Width(200).Height(40).Background(ui.RGB(255, 0, 0)).Transition(hdsItem())
			}
			ui.Box(c.Key("b")).Width(100).Height(40).Background(ui.RGB(0, 0, 255)).Transition(hdsItem())
		})
	}
	tt := ui.NewTester(view, 400, 400)
	tt.Frame()
	red := func() float32 { // how opaque the red row shows, at its middle
		px := tt.Image().RGBAAt(150, 20)
		return 1 - float32(px.G)/255
	}
	blueTop := func() int {
		img := tt.Image()
		for y := 0; y < 120; y++ {
			if px := img.RGBAAt(50, y); px.B > 200 && px.R < 60 {
				return y
			}
		}
		return -1
	}

	show = true
	tt.Frame()
	tt.Advance(110 * time.Millisecond) // half of ENTER: the curve is mostly there
	if a := red(); a < 0.8 || a > 0.99 {
		t.Errorf("enter at 110ms: alpha %.2f, want ENTER's ease-out ≈0.93", a)
	}
	tt.Advance(140 * time.Millisecond)
	if a := red(); a < 0.99 {
		t.Errorf("enter at 250ms: alpha %.2f, want 1", a)
	}
	tt.Advance(time.Second)

	show = false
	tt.Frame()
	tt.Advance(150 * time.Millisecond) // past LEAVE, inside SPRING
	if a := red(); a > 0.02 {
		t.Errorf("exit at 150ms: alpha %.2f, want gone after LEAVE's 140ms", a)
	}
	if y := blueTop(); y <= 1 || y >= 40 {
		t.Errorf("exit at 150ms: the row below is at %d, want on its way up on the spring", y)
	}
	tt.Advance(time.Second)
	if y := blueTop(); y != 0 {
		t.Errorf("settled: the row below is at %d, want 0", y)
	}
}

// TestHdsRevealMotion checks a fold (the Needs you section): its cards stay
// put under the header while the section's height springs, and the rows
// below move with its end, between their two places. The body once sat
// beside the springing box instead of in it, which dropped the cards onto
// the rows and pushed the rows a whole section further down; and the
// groups' own position spring once chased the section, lagging onto the
// cards as it opened.
func TestHdsRevealMotion(t *testing.T) {
	open := true
	a := &App{}
	view := func(c *ui.Context) {
		a.hds.folding = false
		ui.Column(c).Width(300).Height(600).Children(func() {
			ui.Column(c.Key("sect")).Shrink(0).Clip().Padding(7, 0, 0, 0).Children(func() {
				ui.Box(c.Key("head")).Width(200).Height(20)
				a.hds.folding = hdsReveal(c, "reveal", open, func(body ui.Element) {
					body.Children(func() {
						for i := 0; i < 3; i++ {
							ui.Box(c.Key(i)).Width(200).Height(40).Transition(hdsItem()).Children(func() { ui.Text(c, "CARD"+strconv.Itoa(i)) })
						}
					})
				})
				ui.Box(c.Key("tail")).Width(100).Height(10).Children(func() { ui.Text(c, "TAIL") })
			})
			ui.Box(c.Key("row")).Width(100).Height(30).Transition(a.hdsGroupMotion()).Children(func() { ui.Text(c, "ROW") })
		})
	}
	tt := ui.NewTester(view, 300, 600)
	tt.Frame()
	tt.Advance(time.Second)
	y := func(s string) (float32, bool) {
		r, ok := tt.Find(s)
		return r.Y, ok
	}
	cardY, _ := y("CARD0")
	openRow, _ := y("ROW")
	tailY, _ := y("TAIL")
	gap := openRow - tailY // a group below follows the section exactly
	if cardY != 27 || openRow != 157 {
		t.Fatalf("open: card at %v, row at %v, want 27 and 157", cardY, openRow)
	}
	for _, o := range []bool{false, true} {
		open = o
		tt.Frame()
		for i := 0; i < 30; i++ {
			if cy, ok := y("CARD0"); ok && (cy < 26.5 || cy > 27.5) {
				t.Errorf("open=%v, %dms: card at %v, want it still under the header (27)", o, i*16, cy)
			}
			ry, _ := y("ROW")
			if ry < 36.5 || ry > openRow+.5 {
				t.Errorf("open=%v, %dms: row at %v, want between 37 and %v", o, i*16, ry, openRow)
			}
			if ty, _ := y("TAIL"); ry-ty < gap-.5 || ry-ty > gap+.5 {
				t.Errorf("open=%v, %dms: row %v below the section's end, want %v", o, i*16, ry-ty, gap)
			}
			tt.Advance(16 * time.Millisecond)
		}
		tt.Advance(time.Second)
		want := openRow
		if !o {
			want = 37
		}
		if ry, _ := y("ROW"); ry < want-.5 || ry > want+.5 {
			t.Errorf("open=%v settled: row at %v, want %v", o, ry, want)
		}
	}
}
