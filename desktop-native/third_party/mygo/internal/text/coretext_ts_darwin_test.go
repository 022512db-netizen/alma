//go:build darwin

package text

import (
	"fmt"
	"strings"
	"testing"
)

var tsPara = strings.Repeat("长会话里拖动侧边分隔线时，聊天区宽度每帧都变 — every paragraph is broken at a new width, 🙂 and a-b -> c wraps where a browser would. ", 12)

func tsLines(l *Layout) string {
	var b strings.Builder
	for _, ln := range l.Lines {
		fmt.Fprintf(&b, "%d-%d %.3f|", ln.Start, ln.End, ln.Width)
	}
	return b.String()
}

// A paragraph broken at many widths with its typesetter kept breaks as one
// made afresh at each, and the second width reuses the first's typesetter.
func TestKeptTypesetterBreaksAsAFreshOne(t *testing.T) {
	s := newSystem()
	e, ok := s.engine().(*coreText)
	if !ok {
		t.Skip("not Core Text")
	}
	spans := EncodeSpans([]Span{{End: 20, Weight: 700}, {End: 40, Italic: true}})
	st := Style{Family: "system-ui", Size: 13, LineHeight: 1.5}
	for w := float32(180); w < 720; w += 37 {
		kept := tsLines(s.Layout(Params{Text: tsPara, Style: st, Spans: spans, Width: w}))
		if len(e.ts.cur)+len(e.ts.old) == 0 {
			t.Fatal("no typesetter kept for a paragraph broken at a width")
		}
		e.ts.clear()
		clear(s.layouts)
		s.layoutBytes = 0
		s.oldest, s.newest = nil, nil
		freshAt := tsLines(s.Layout(Params{Text: tsPara, Style: st, Spans: spans, Width: w}))
		if kept != freshAt {
			t.Fatalf("width %v: kept %s\nfresh %s", w, kept, freshAt)
		}
	}
}

func TestTsCacheGenerations(t *testing.T) {
	if err := loadCoreText(); err != nil {
		t.Skip(err)
	}
	var c tsCache
	released := 0
	rel := ct.release
	ct.release = func(uintptr) { released++ }
	defer func() { ct.release = rel }()
	for i := range tsGenEntries {
		c.put(tsKey{text: fmt.Sprint(i)}, &tsEntry{t: uintptr(i + 1)})
	}
	if g := c.get(tsKey{text: "0"}); g == nil || g.t != 1 {
		t.Fatal("a kept typesetter not found")
	}
	c.put(tsKey{text: "new"}, &tsEntry{t: 9999}) // rotates: the first generation is the older
	if released != 0 {
		t.Fatalf("released %d on the first rotation", released)
	}
	if g := c.get(tsKey{text: "5"}); g == nil || g.t != 6 { // moved into the newer
		t.Fatal("an older typesetter lost on rotation")
	}
	for i := range tsGenEntries {
		c.put(tsKey{text: fmt.Sprint("b", i)}, &tsEntry{t: uintptr(10000 + i)})
	}
	if released != tsGenEntries-1 {
		t.Fatalf("released %d, want the %d not used for a generation", released, tsGenEntries-1)
	}
	if c.get(tsKey{text: "7"}) != nil {
		t.Fatal("a released typesetter still found")
	}
	released = 0
	n := len(c.cur) + len(c.old)
	c.clear()
	if released != n || len(c.cur)+len(c.old) != 0 {
		t.Fatalf("clear released %d of %d", released, n)
	}
}

// A paragraph laid out at a new width each time, as a pane whose divider
// is dragged lays its text out each frame.
func BenchmarkLayoutNewWidth(b *testing.B) {
	for _, keep := range []bool{false, true} {
		b.Run(fmt.Sprint("keep=", keep), func(b *testing.B) {
			tsKeep = keep
			defer func() { tsKeep = true }()
			s := newSystem()
			st := Style{Family: "system-ui", Size: 13, LineHeight: 1.5}
			w := float32(300)
			for b.Loop() {
				w += 0.5
				if w > 900 {
					w = 300
				}
				s.Layout(Params{Text: tsPara, Style: st, Width: w})
			}
		})
	}
}
