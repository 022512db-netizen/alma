package text

import (
	"testing"
	"time"
)

// A page left for another, as a conversation for the agents' page, keeps
// its layouts while that page animates for hundreds of frames, even past
// the 8 MB once kept: laying a long conversation out again stalled the
// way back on Linux. Left alone for long enough, it lets them go.
func TestEndFrameKeepsAPageLeft(t *testing.T) {
	s := &System{layouts: map[Params]*cached{}, now: time.Now().UnixNano()}
	add := func(text string, bytes int) *cached {
		c := &cached{layout: Layout{Params: Params{Text: text}}, bytes: bytes}
		s.layouts[c.layout.Params] = c
		s.layoutBytes += bytes
		s.useLayout(c)
		return c
	}
	page := add("conversation", 12<<20)
	s.EndFrame()
	other := add("agents", 1<<20)
	for range 600 {
		s.useLayout(other)
		s.EndFrame()
	}
	if _, ok := s.layouts[page.layout.Params]; !ok {
		t.Fatal("the conversation's layout went while the other page animated")
	}
	page.usedAt -= int64(2 * idleLayoutTime)
	s.EndFrame()
	if _, ok := s.layouts[page.layout.Params]; ok {
		t.Fatal("a layout no frame used for minutes was kept")
	}
	if _, ok := s.layouts[other.layout.Params]; !ok {
		t.Fatal("the shown page's layout went")
	}
}

// Past the budget for layouts no recent frame used, the oldest go.
func TestEndFrameBudget(t *testing.T) {
	s := &System{layouts: map[Params]*cached{}}
	var old []*cached
	for i := range 3 {
		c := &cached{layout: Layout{Params: Params{Text: string(rune('a' + i))}}, bytes: 16 << 20}
		s.layouts[c.layout.Params] = c
		s.layoutBytes += c.bytes
		s.useLayout(c)
		old = append(old, c)
	}
	for range liveLayoutFrames + 1 {
		s.EndFrame()
	}
	if s.layoutBytes > keptLayoutBytes {
		t.Fatalf("kept %d MB of unused layouts, want at most %d", s.layoutBytes>>20, keptLayoutBytes>>20)
	}
	if _, ok := s.layouts[old[0].layout.Params]; ok {
		t.Fatal("the oldest layout was kept over the budget")
	}
}

// A layout an element keeps and draws every frame, never asking Layout for
// it again, stays in the cache as one in use: past the budget of layouts no
// recent frame used, those go, not it. A long conversation's rows drawn
// from layouts their elements kept were let go otherwise, and laid out
// anew, a thousand at once, as they came back (Discord: Sloan).
func TestKeepHoldsLayoutsDrawn(t *testing.T) {
	s := &System{layouts: map[Params]*cached{}, now: time.Now().UnixNano()}
	add := func(text string, bytes int) *Layout {
		c := &cached{layout: Layout{Params: Params{Text: text}}, bytes: bytes}
		s.layouts[c.layout.Params] = c
		s.layoutBytes += bytes
		c.in, c.layout.cache = true, c
		s.useLayout(c)
		return &c.layout
	}
	drawn := add("drawn", 20<<20)
	idle := add("idle", 20<<20)
	for range 20 {
		s.Keep(drawn)
		s.EndFrame()
	}
	if _, ok := s.layouts[drawn.Params]; !ok {
		t.Fatal("a layout drawn every frame went")
	}
	if _, ok := s.layouts[idle.Params]; ok {
		t.Fatal("a layout no frame used stayed past the budget")
	}
	// One the cache let go is not taken back by Keep.
	s.Keep(idle)
	if _, ok := s.layouts[idle.Params]; ok || s.layoutBytes != 20<<20 {
		t.Fatalf("Keep took back a layout the cache let go: %d bytes", s.layoutBytes)
	}
	var none *System
	none.Keep(drawn)
}
