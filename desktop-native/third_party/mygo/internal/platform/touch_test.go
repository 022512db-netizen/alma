package platform

import (
	"math"
	"testing"
	"time"
)

var touchT0 = time.Unix(1_700_000_000, 0)

func at(ms int) time.Time { return touchT0.Add(time.Duration(ms) * time.Millisecond) }

func kinds(evs []SurfaceEvent) []SurfaceEventKind {
	var k []SurfaceEventKind
	for _, ev := range evs {
		k = append(k, ev.Kind)
	}
	return k
}

func scrolled(evs []SurfaceEvent) (dx, dy float64) {
	for _, ev := range evs {
		if ev.Kind == PointerScroll {
			dx += ev.DX
			dy += ev.DY
		}
	}
	return dx, dy
}

// A tap clicks where the finger landed, and nothing hovers after it.
func TestTouchTapClicks(t *testing.T) {
	var g TouchGesture
	if evs := g.Begin(1, 100, 200, at(0)); len(evs) != 0 {
		t.Fatalf("down: %v", kinds(evs))
	}
	if evs := g.Move(1, 103, 202, at(30)); len(evs) != 0 {
		t.Fatalf("a move within the slop scrolled: %v", kinds(evs))
	}
	evs := g.End(1, 103, 202, at(80), false)
	want := []SurfaceEventKind{PointerDown, PointerUp, PointerLeave}
	if got := kinds(evs); !equalKinds(got, want) {
		t.Fatalf("tap = %v, want %v", got, want)
	}
	if evs[0].X != 100 || evs[0].Y != 200 || evs[0].Button != 0 || evs[1].Button != 0 {
		t.Fatalf("tap pressed %+v", evs[0])
	}
	if g.Coasting() {
		t.Fatal("a tap coasts")
	}
}

// A finger held still right-clicks, as Windows's press and hold does.
func TestTouchLongPressRightClicks(t *testing.T) {
	var g TouchGesture
	g.Begin(1, 10, 10, at(0))
	evs := g.End(1, 10, 10, at(700), false)
	if len(evs) < 2 || evs[0].Kind != PointerDown || evs[0].Button != 1 || evs[1].Kind != PointerUp || evs[1].Button != 1 {
		t.Fatalf("long press = %+v", evs)
	}
}

// A swipe scrolls with the finger, as a touchpad's phased gesture, and
// presses nothing: no text is selected.
func TestTouchSwipeScrolls(t *testing.T) {
	var g TouchGesture
	g.Begin(1, 100, 400, at(0))
	var all []SurfaceEvent
	// The finger moves up 300 DIPs, slowly, and rests before lifting.
	for i := 1; i <= 30; i++ {
		all = append(all, g.Move(1, 100, 400-float64(i)*10, at(i*50))...)
	}
	all = append(all, g.End(1, 100, 100, at(30*50+300), false)...)
	for _, ev := range all {
		if ev.Kind == PointerDown || ev.Kind == PointerUp {
			t.Fatalf("a swipe pressed: %v", kinds(all))
		}
	}
	scrolls := 0
	for _, ev := range all {
		if ev.Kind != PointerScroll {
			continue
		}
		if !ev.Precise {
			t.Fatalf("touch scroll not precise: %+v", ev)
		}
		want := ScrollPhaseChanged
		switch scrolls {
		case 0:
			want = ScrollPhaseBegan
		case 30:
			want = ScrollPhaseEnded
		}
		if ev.Phase != want {
			t.Fatalf("scroll %d phase %v, want %v", scrolls, ev.Phase, want)
		}
		scrolls++
	}
	if scrolls != 31 {
		t.Fatalf("%d scrolls, want 31", scrolls)
	}
	// Up 300 DIPs moves the content up: it scrolls down by as much, the
	// way the wheel turned toward the user scrolls.
	if dx, dy := scrolled(all); dx != 0 || dy != 300 {
		t.Fatalf("scrolled %v, %v, want 0, 300", dx, dy)
	}
	if g.Coasting() {
		t.Fatal("a finger that rested before lifting coasts")
	}
	if last := all[len(all)-1]; last.Kind != PointerLeave {
		t.Fatalf("last %v, want PointerLeave", last.Kind)
	}
}

// A flick coasts on after the finger lifts, slowing until it stops, and
// a finger landing on the coasting content stops it without clicking.
func TestTouchFlickCoasts(t *testing.T) {
	var g TouchGesture
	g.Begin(1, 100, 100, at(0))
	for i := 1; i <= 6; i++ {
		g.Move(1, 100, 100+float64(i)*20, at(i*10)) // down at 2000 DIPs a second
	}
	evs := g.End(1, 100, 220, at(65), false)
	if !g.Coasting() {
		t.Fatalf("a flick doesn't coast: %v", kinds(evs))
	}
	if last := evs[len(evs)-1]; last.Kind != PointerScroll || last.Phase != ScrollPhaseEnded {
		t.Fatalf("lift ends with %+v, want the gesture's end", last)
	}
	first := g.Coast(at(81))
	if len(first) != 1 || !first[0].Momentum || first[0].Phase != ScrollPhaseMomentum || first[0].DY >= 0 {
		t.Fatalf("first coast %+v, want momentum scrolling up", first)
	}
	prev := math.Abs(first[0].DY)
	total := first[0].DY
	ms := 81
	for g.Coasting() && ms < 10_000 {
		ms += 16
		for _, ev := range g.Coast(at(ms)) {
			if ev.Kind == PointerScroll && ev.Phase == ScrollPhaseMomentum {
				if math.Abs(ev.DY) > prev+1e-9 {
					t.Fatalf("coasting sped up at %dms: %v after %v", ms, ev.DY, prev)
				}
				prev = math.Abs(ev.DY)
				total += ev.DY
			}
		}
	}
	if g.Coasting() {
		t.Fatal("coasting never stopped")
	}
	// 2000 DIPs a second with a 0.5s friction goes about 1000 DIPs.
	if total > -800 || total < -1100 {
		t.Fatalf("coasted %v DIPs, want about -1000", total)
	}

	// Again, caught by a finger.
	g.Begin(1, 100, 100, at(20_000))
	for i := 1; i <= 6; i++ {
		g.Move(1, 100, 100+float64(i)*20, at(20_000+i*10))
	}
	g.End(1, 100, 220, at(20_065), false)
	g.Coast(at(20_081))
	evs = g.Begin(2, 300, 300, at(20_100))
	if len(evs) != 1 || evs[0].Phase != ScrollPhaseMomentumEnded || g.Coasting() {
		t.Fatalf("a finger landing on coasting content: %+v", evs)
	}
	evs = g.End(2, 300, 300, at(20_150), false)
	if got := kinds(evs); !equalKinds(got, []SurfaceEventKind{PointerLeave}) {
		t.Fatalf("the catching finger's lift = %v, want only PointerLeave", got)
	}
}

// Two fingers pinch to zoom, and tap nothing.
func TestTouchPinchZooms(t *testing.T) {
	var g TouchGesture
	g.Begin(1, 100, 100, at(0))
	g.Begin(2, 200, 100, at(10))
	evs := g.Move(2, 300, 100, at(30))
	zoomed := false
	for _, ev := range evs {
		if ev.Kind == PointerZoom && math.Abs(ev.Scale-2) < 1e-9 {
			zoomed = true
		}
	}
	if !zoomed {
		t.Fatalf("pinch = %+v", evs)
	}
	g.End(2, 300, 100, at(40), false)
	for _, ev := range g.End(1, 100, 100, at(50), false) {
		if ev.Kind == PointerDown {
			t.Fatal("a pinch clicked")
		}
	}
}

// A canceled touch neither taps nor coasts, and Cancel ends a gesture.
func TestTouchCancel(t *testing.T) {
	var g TouchGesture
	g.Begin(1, 10, 10, at(0))
	if got := kinds(g.End(1, 10, 10, at(20), true)); !equalKinds(got, []SurfaceEventKind{PointerLeave}) {
		t.Fatalf("canceled tap = %v", got)
	}
	g.Begin(1, 10, 10, at(100))
	g.Move(1, 10, 60, at(110))
	evs := g.Cancel()
	if len(evs) != 2 || evs[0].Phase != ScrollPhaseEnded || evs[1].Kind != PointerLeave || g.Coasting() {
		t.Fatalf("Cancel = %+v", evs)
	}
	if evs := g.Move(1, 10, 90, at(120)); evs != nil {
		t.Fatalf("a canceled finger moved: %+v", evs)
	}
}

// Fingers tracks active touch points across begin, pinch, lift and cancel
// so Safari gesture handlers avoid double-zooming two-finger touch pinches.
func TestTouchFingers(t *testing.T) {
	var g TouchGesture
	if g.Fingers() != 0 {
		t.Fatalf("initial Fingers = %d, want 0", g.Fingers())
	}
	g.Begin(1, 100, 100, at(0))
	if g.Fingers() != 1 {
		t.Fatalf("after 1st Begin: Fingers = %d, want 1", g.Fingers())
	}
	g.Begin(1, 100, 100, at(5)) // duplicate id ignored
	if g.Fingers() != 1 {
		t.Fatalf("after duplicate Begin: Fingers = %d, want 1", g.Fingers())
	}
	g.Begin(2, 200, 100, at(10))
	if g.Fingers() != 2 {
		t.Fatalf("after 2nd Begin: Fingers = %d, want 2", g.Fingers())
	}
	g.End(2, 200, 100, at(20), false)
	if g.Fingers() != 1 {
		t.Fatalf("after lifting 2nd finger: Fingers = %d, want 1", g.Fingers())
	}
	g.Cancel()
	if g.Fingers() != 0 {
		t.Fatalf("after Cancel: Fingers = %d, want 0", g.Fingers())
	}
}

func equalKinds(a, b []SurfaceEventKind) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
