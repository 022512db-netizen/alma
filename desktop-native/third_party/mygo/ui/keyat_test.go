package ui

import "testing"

// After a press in a scroller that took no focus, the page keys scroll it
// though the pointer went on over another one, as in a browser.
func TestKeyScrollAfterPress(t *testing.T) {
	var a, b ScrollState
	tt := NewTester(func(c *Context) {
		Row(c).Children(func() {
			Scroll(c.Key("a")).TrackScroll(&a).Width(200).Height(300).Children(func() {
				Box(c).Width(200).Height(3000)
			})
			Scroll(c.Key("b")).TrackScroll(&b).Width(200).Height(300).Children(func() {
				Box(c).Width(200).Height(3000)
			})
		})
	}, 400, 300)
	tt.Frame()
	tt.ClickAt(100, 150)
	tt.Move(300, 150)
	tt.Frame()
	tt.Key(0, KeyPageDown)
	tt.Frame()
	if a.Y == 0 || b.Y != 0 {
		t.Fatalf("a %v b %v, want a scrolled", a.Y, b.Y)
	}
}
