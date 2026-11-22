package app

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestW6DiffMemoryBounded: scrolling past many large Edit diffs (Discord,
// Sloan: a chat of ~2000 tool calls, its rails open) keeps the memory of
// the diffs drawn lately only, and a diff drawn again after giving its
// lines back rebuilds them, highlighted, where it was scrolled.
func TestW6DiffMemoryBounded(t *testing.T) {
	a := New()
	defer a.Close()
	clear(w6Diffs)
	w6DiffBytes = 0
	defer func() { clear(w6Diffs); w6DiffBytes = 0 }()

	text := func(n, salt int) string {
		var b strings.Builder
		for l := range n {
			fmt.Fprintf(&b, "func f%d_%d(x int) int { return x*%d + %d } // %s\n", salt, l, l, salt, strings.Repeat("z", l%40))
		}
		return b.String()
	}
	const diffs = 200
	shown := 0
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Background(paletteLight.Background).Children(func() {
			k := shown % diffs
			a.w6Diff(c, paletteLight, fmt.Sprintf("mem-%d", k), text(300, k), text(305, k+1), "main.go", 1)
		})
	}, 700, 520)
	peak := 0
	for i := range diffs {
		shown = i
		tt.Frame()
		tt.Advance(20 * time.Millisecond)
		peak = max(peak, w6DiffBytes)
	}
	one := w6Diffs["mem-0"]
	if one == nil {
		t.Fatal("no diff state")
	}
	big := w6DiffSize(w6Diffs[fmt.Sprintf("mem-%d", diffs-1)])
	if big < 100<<10 {
		t.Fatalf("a 300-line diff holds %d bytes: the test's diffs are too small to tell", big)
	}
	if peak > w6DiffBudget+2*big {
		t.Errorf("diffs held %d MB at most, over the %d MB budget (%d KB a diff)", peak>>20, w6DiffBudget>>20, big>>10)
	}
	if one.lines != nil || one.hl != nil {
		t.Errorf("the diff drawn first still holds its lines")
	}

	// Drawn again: rebuilt and highlighted, its scroll kept.
	one.scroll.Y = 90
	shown = 0
	tt.Frame()
	tt.Advance(400 * time.Millisecond)
	tt.Frame()
	if len(one.lines) == 0 || one.hl == nil {
		t.Errorf("the diff drawn again has no lines (%d) or highlight", len(one.lines))
	}
	if one.scroll.Y != 90 {
		t.Errorf("the diff drawn again lost its scroll: %v", one.scroll.Y)
	}
}
