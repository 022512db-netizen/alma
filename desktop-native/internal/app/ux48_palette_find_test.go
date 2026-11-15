package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// A palette pick of a message match opens the thread with find on the
// query, at the thread's first match; a title match opens it plainly.
func TestUx48PaletteMatchOpensFind(t *testing.T) {
	a, ts := findSeed(20)
	tt := ui.NewTester(a.View, 1200, 800)
	frames := func(n int) {
		for i := 0; i < n; i++ {
			tt.Advance(16 * time.Millisecond)
			tt.Frame()
		}
	}
	frames(3)
	if first, _ := ts.list.Visible(); first == 0 {
		t.Fatal("the thread should open at its end")
	}
	a.openPalette()
	a.pal.query = "Question 0 "
	a.paletteSelect(palRow{kind: palThread, thread: &palThreadResult{id: ts.id, title: "x", snippet: "Question 0", matches: 1}}, false)
	frames(8)
	if !a.find.open || a.find.query != "Question 0" {
		t.Fatalf("find open %v query %q", a.find.open, a.find.query)
	}
	if len(a.find.hits) == 0 || a.find.idx != 0 {
		t.Fatalf("hits %d idx %d", len(a.find.hits), a.find.idx)
	}
	if first, last := ts.list.Visible(); 0 < first || 0 > last {
		t.Fatalf("the first match is not in view: [%d, %d]", first, last)
	}
	a.findClose()

	a.openPalette()
	a.pal.query = "deploy"
	a.paletteSelect(palRow{kind: palThread, thread: &palThreadResult{id: ts.id, title: "deploy"}}, false)
	frames(2)
	if a.find.open {
		t.Fatal("a title match opened find")
	}
}
