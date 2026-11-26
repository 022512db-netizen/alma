package app

import (
	"crypto/sha256"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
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
			if !w.built && w.w > 0 {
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
		if !w.built && w.w > 900 {
			t.Fatalf("row %s kept a height measured %v wide in a 900 wide window", k, w.w)
		}
	}
}

// TestTimelineCullBigTurn: Sloan's chat with every turn's timeline open,
// scrolled to the top and down again. Finished phases and thoughts
// scrolled away keep their height unbuilt, and every frame lays out as
// it does with nothing kept.
func TestTimelineCullBigTurn(t *testing.T) {
	run := func(off bool) (shots [][32]byte, kinds map[string]int) {
		msgCullOff = off
		defer func() { msgCullOff = false }()
		a, _ := tlApp(1, 0)
		snaps := map[string]*api.ThreadWithMessages{"t0": icSloanThread("t0", false)}
		snaps["t0"].Thread = a.threads[0]
		tt := ui.NewTester(func(c *ui.Context) { a.View(c) }, 1200, 800)
		tlOpen(a, snaps, "t0")
		tt.Frame()
		tt.Advance(time.Second)
		snap := func() [32]byte { return sha256.Sum256(tt.Image().Pix) } // what shows
		scroll := func(dy float32, n int) {
			for i := 0; i < n; i++ {
				for _, st := range a.msgState().segs {
					st.timeline = true
				}
				tt.Wheel(400, 400, 0, dy)
				tt.Frame()
				tt.Advance(8 * time.Millisecond) // the wheel eases: give it time
				if i%5 == 0 {
					shots = append(shots, snap())
				}
			}
			tt.Advance(time.Second)
			tt.Frame()
			shots = append(shots, snap())
		}
		scroll(-300, 150)
		scroll(300, 150)
		kinds = map[string]int{}
		for k, w := range msgCullW[a] {
			if w.built || w.w <= 0 {
				continue
			}
			switch {
			case strings.Contains(k, "-ph-"):
				kinds["phase"]++
			case strings.Contains(k, "-think-"):
				kinds["think"]++
			default:
				kinds["row"]++
			}
		}
		return shots, kinds
	}
	run(true) // a first run fetches what loads late (link favicons) into the shared caches
	want, _ := run(true)
	got, kinds := run(false)
	if kinds["phase"] == 0 || kinds["think"] == 0 {
		t.Fatalf("finished phases/thoughts were not kept unbuilt: %v", kinds)
	}
	if len(got) != len(want) {
		t.Fatalf("%d shots, want %d", len(got), len(want))
	}
	if distinct := map[[32]byte]bool{}; true {
		for _, h := range want {
			distinct[h] = true
		}
		if len(distinct) < 10 {
			t.Fatalf("only %d distinct shots of %d: the scroll did not move", len(distinct), len(want))
		}
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("shot %d of %d draws otherwise than with nothing kept", i, len(want))
		}
	}
	t.Logf("kept unbuilt: %v", kinds)
}
