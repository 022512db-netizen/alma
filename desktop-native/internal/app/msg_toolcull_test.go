package app

import (
	"reflect"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestToolCullKeepsLayout: with every turn's rail open, tool rows scrolled
// far away keep their height unbuilt; scrolling there and back lands on
// the same layout, the rows in view built in full, and a width change
// rebuilds the kept rows rather than keep heights for the old width.
func TestToolCullKeepsLayout(t *testing.T) {
	tlTools, tlBashLines = 12, 30
	defer func() { tlTools, tlBashLines = 0, 30 }()
	a, snaps := tlApp(1, 12)
	tt := ui.NewTester(func(c *ui.Context) { a.View(c) }, 1200, 800)
	tlOpen(a, snaps, "t0")
	tt.Frame()
	tt.Advance(time.Second)
	for _, st := range a.msgState().segs {
		st.timeline = true
	}
	tt.Frame()
	tt.Advance(time.Second)
	type pos struct {
		s string
		r ui.Rect
	}
	snap := func() []pos {
		var out []pos
		for _, s := range tt.Texts() {
			r, _ := tt.Find(s)
			out = append(out, pos{s, r})
		}
		return out
	}
	// Both ends of the list are fixed places: start at the top, go to the
	// end and come back.
	for i := 0; i < 200; i++ {
		tt.Wheel(400, 400, 0, 400)
		tt.Frame()
	}
	tt.Advance(time.Second)
	before := snap()
	culled := func() int {
		n := 0
		for _, w := range msgCullW[a] {
			if w > 0 {
				n++
			}
		}
		return n
	}
	for i := 0; i < 200; i++ {
		tt.Wheel(400, 400, 0, -400)
		tt.Frame()
	}
	tt.Advance(time.Second)
	if culled() == 0 {
		t.Fatalf("no tool row was kept unbuilt after scrolling away")
	}
	for i := 0; i < 200; i++ {
		tt.Wheel(400, 400, 0, 400)
		tt.Frame()
	}
	tt.Advance(time.Second)
	if after := snap(); !reflect.DeepEqual(before, after) {
		for i := range min(len(before), len(after)) {
			if before[i] != after[i] {
				t.Fatalf("the layout moved after scrolling away and back (%d vs %d texts): first change at %d: %v -> %v", len(before), len(after), i, before[i], after[i])
			}
		}
		t.Fatalf("the layout moved: %d texts, then %d", len(before), len(after))
	}
	details := 0
	for _, p := range before {
		if p.s == "func f() { return }" || p.s == "new line" || p.s == "compiling package with a long line of output here" {
			details++
		}
	}
	if details == 0 {
		t.Fatalf("no tool detail in view to compare: %q", tt.Texts())
	}
	// A narrower window: the kept rows are built again at the new width.
	tt.SetSize(900, 800)
	tt.Frame()
	tt.Frame()
	tt.Advance(time.Second)
	for k, w := range msgCullW[a] {
		if w > 0 && w > 900 {
			t.Fatalf("row %s kept a height measured %v wide in a 900 wide window", k, w)
		}
	}
}
