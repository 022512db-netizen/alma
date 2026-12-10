package app

import (
	"testing"

	"github.com/egoist/mygo"
)

func TestWinOffScreen(t *testing.T) {
	two := []mygo.Display{
		{WorkArea: mygo.Rectangle{X: 0, Y: 0, Width: 1920, Height: 1040}, Primary: true},
		{WorkArea: mygo.Rectangle{X: 1920, Y: 0, Width: 2560, Height: 1400}},
	}
	one := two[:1]
	for _, c := range []struct {
		name string
		b    mygo.Rectangle
		ds   []mygo.Display
		off  bool
	}{
		{"on the primary", mygo.Rectangle{X: 100, Y: 100, Width: 1200, Height: 800}, one, false},
		{"on the display unplugged since", mygo.Rectangle{X: 2200, Y: 200, Width: 1200, Height: 800}, one, true},
		{"on the second display", mygo.Rectangle{X: 2200, Y: 200, Width: 1200, Height: 800}, two, false},
		{"a resolution lowered under it", mygo.Rectangle{X: 1900, Y: 1020, Width: 1200, Height: 800}, one, true},
		{"a sliver left", mygo.Rectangle{X: 1880, Y: 100, Width: 1200, Height: 800}, one, true},
		{"enough of an edge left", mygo.Rectangle{X: 1700, Y: 100, Width: 1200, Height: 800}, one, false},
		{"far off, as a minimized window on Windows", mygo.Rectangle{X: -32000, Y: -32000, Width: 160, Height: 28}, two, true},
		{"no displays known", mygo.Rectangle{X: 9000, Y: 9000, Width: 800, Height: 600}, nil, false},
	} {
		if got := winOffScreen(c.b, c.ds); got != c.off {
			t.Errorf("%s: winOffScreen = %v, want %v", c.name, got, c.off)
		}
	}
}
