//go:build darwin

package app

import "testing"

// The pointer leaves the phone's display for its last spot on the Mac,
// else the main display's middle (Discord: xiaoyumuxi).
func TestSlvlBackLeavesThePhonesDisplay(t *testing.T) {
	area := slpRect{X: -393, Y: 0, W: 393, H: 852}
	prevLast, prevHome := slvl.last.Load(), slvl.home.Load()
	t.Cleanup(func() { slvl.last.Store(prevLast); slvl.home.Store(prevHome) })

	if !slvlIn(slvlPoint{-10, 400}, area) || slvlIn(slvlPoint{0, 400}, area) || slvlIn(slvlPoint{-10, 900}, area) {
		t.Fatal("slvlIn")
	}
	slvl.last.Store(&slvlPoint{5, 300})
	slvl.home.Store(&slvlPoint{756, 491})
	if p, ok := slvlBack(area); !ok || p != (slvlPoint{5, 300}) {
		t.Fatalf("last: %v %v", p, ok)
	}
	slvl.last.Store(&slvlPoint{-20, 300}) // left there by the phone
	if p, ok := slvlBack(area); !ok || p != (slvlPoint{756, 491}) {
		t.Fatalf("home: %v %v", p, ok)
	}
	slvl.last.Store(nil)
	slvl.home.Store(nil)
	if _, ok := slvlBack(area); ok {
		t.Fatal("nowhere to go answered a spot")
	}
}
