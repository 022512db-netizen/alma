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
