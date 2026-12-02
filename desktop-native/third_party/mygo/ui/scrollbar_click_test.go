package ui

import "testing"

// A click on an overlay bar's track brings the thumb under the pointer, a
// row as wide as the list notwithstanding; the thumb still drags; and a
// button half under the bar is pressed off it. (alma patch)
func TestScrollbarTrackClick(t *testing.T) {
	var sc ScrollState
	rowClicks, xClicks, xHover := 0, 0, false
	tt := NewTester(func(c *Context) {
		Scroll(c.Key("s")).TrackScroll(&sc).Width(300).Height(300).Children(func() {
			for i := 0; i < 75; i++ {
				b := ButtonBase(c.Key(i)).FillWidth().Height(40)
				b.Children(func() {
					if i == 3 { // off the thumb, at the top
						x := ButtonBase(c.Key("x")).Absolute().Right(5).Top(10).Width(20).Height(20)
						xHover = x.Hovered()
						if x.Clicked() {
							xClicks++
						}
					}
				})
				if b.Clicked() {
					rowClicks++
				}
			}
		})
	}, 300, 300)
	tt.Frame()
	tt.Frame()

	// The track, well below the thumb at the top.
	tt.Move(295, 250)
	tt.Frame()
	tt.Press(295, 250)
	tt.Release(295, 250)
	tt.Frame()
	tt.Frame()
	if sc.Y < 2000 || rowClicks != 0 {
		t.Fatalf("a click on the track: offset %v, row clicks %d; want the thumb there (offset > 2000) and no row clicked", sc.Y, rowClicks)
	}

	// The thumb drags: up 100 DIPs is a thousand of content.
	from := sc.Y
	tt.Move(294, 250)
	tt.Frame()
	tt.Press(294, 250)
	tt.Move(294, 200)
	tt.Move(294, 150)
	tt.Release(294, 150)
	tt.Frame()
	tt.Frame()
	if d := from - sc.Y; d < 800 || d > 1200 {
		t.Fatalf("a drag up 100 DIPs moved the content %v, want about 1000 (%v → %v)", d, from, sc.Y)
	}

	// On the bar, the button under it doesn't hover: a click there goes
	// to the bar.
	sc.Y = 0
	tt.Frame()
	tt.Move(296, 140)
	tt.Frame()
	tt.Frame()
	if xHover {
		t.Fatal("the × under the bar hovers with the pointer on the bar")
	}
	tt.Move(285, 140)
	tt.Frame()
	tt.Frame()
	if !xHover {
		t.Fatal("the × off the bar does not hover")
	}

	// The button half under the bar, pressed at its middle, off the bar.
	sc.Y = 0
	tt.Frame()
	tt.Frame()
	tt.Move(285, 140)
	tt.Frame()
	tt.Press(285, 140)
	tt.Release(285, 140)
	tt.Frame()
	tt.Frame()
	if xClicks != 1 || sc.Y != 0 {
		t.Fatalf("the × half under the bar: %d clicks (rows %d), offset %v; want 1 click and no scroll", xClicks, rowClicks, sc.Y)
	}
}
