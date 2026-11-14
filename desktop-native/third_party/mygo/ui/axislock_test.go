package ui

import "testing"

// A touchpad swipe across a wide row is sideways even when the fingers
// drift a little up or down: the list it sits in stays at its end and goes
// on following it, also once the row can scroll no further.
func TestAxisLock(t *testing.T) {
	var ls ListState
	ls.FollowEnd = true
	var wide ScrollState
	tt := NewTester(func(c *Context) {
		List(c.Key("l"), &ls, 30, func(i int) {
			if i < 29 {
				Box(c.Key(i)).Height(40).FillWidth()
				return
			}
			ScrollHorizontal(c.Key("wide")).TrackScroll(&wide).Height(40).FillWidth().Children(func() {
				Box(c).Width(1200).Height(40)
			})
		}).Width(400).Height(300)
	}, 400, 300)
	for i := 0; i < 3; i++ {
		tt.Frame()
	}
	if !ls.AtEnd() {
		t.Fatal("not at the end to begin with")
	}
	for i := 0; i < 60; i++ { // well past the row's own end
		tt.Scroll(200, 280, 30, -4)
		tt.Frame()
	}
	tt.Frame()
	if wide.X == 0 {
		t.Fatal("the row did not scroll sideways")
	}
	if !ls.AtEnd() {
		t.Fatal("a sideways swipe left the end")
	}
	tt.Scroll(200, 280, 2, -60)
	tt.Frame()
	tt.Frame()
	if ls.AtEnd() {
		t.Fatal("an upward swipe kept the end")
	}
}
