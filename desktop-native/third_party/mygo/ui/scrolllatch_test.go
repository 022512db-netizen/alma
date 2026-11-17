package ui

import (
	"testing"
	"time"
)

// A swipe through a list goes on scrolling the list when a card that
// scrolls of its own comes under the resting pointer, and what passes
// under it doesn't hover until the scrolling stops; the next swipe, over
// the card, scrolls the card.
func TestScrollLatch(t *testing.T) {
	var ls ListState
	var card ScrollState
	hovered := -1
	tt := NewTester(func(c *Context) {
		hovered = -1
		List(c.Key("l"), &ls, 40, func(i int) {
			if i == 8 {
				Scroll(c.Key("card")).TrackScroll(&card).Height(100).FillWidth().Children(func() {
					Box(c).Height(400).FillWidth()
				})
				return
			}
			b := Box(c.Key(i)).Height(40).FillWidth()
			if b.Hovered() {
				hovered = i
			}
		}).Width(400).Height(300)
	}, 400, 300)
	for i := 0; i < 3; i++ {
		tt.Frame()
	}
	tt.Move(200, 150)
	tt.Frame()
	if hovered != 3 {
		t.Fatalf("row %d hovers under the pointer, want 3", hovered)
	}
	// One swipe and its momentum: an event a frame, the clock barely
	// moving, the card passing under the pointer.
	for i := 0; i < 30; i++ {
		tt.Scroll(200, 150, 0, 20)
		tt.Advance(8 * time.Millisecond)
		tt.Frame()
		if card.Y != 0 {
			t.Fatalf("event %d: the card took the swipe (Y %.1f), offset %.1f", i, card.Y, ls.Offset())
		}
		if hovered != 3 && hovered != -1 { // row 3 goes once out of sight
			t.Fatalf("event %d: row %d hovers mid-swipe", i, hovered)
		}
	}
	if ls.Offset() < 590 {
		t.Fatalf("the list stopped at %.1f", ls.Offset())
	}
	tt.Advance(time.Second)
	tt.Frame()
	if hovered < 0 {
		t.Fatal("the hover did not catch up once the swipe stopped")
	}
	// A new swipe begins over the card, scrolled back under the pointer.
	ls.ScrollTo(8, Start)
	tt.Frame()
	tt.Frame()
	tt.Scroll(200, 40, 0, 20)
	tt.Frame()
	if card.Y == 0 {
		t.Fatal("a swipe begun over the card did not scroll it")
	}
}
