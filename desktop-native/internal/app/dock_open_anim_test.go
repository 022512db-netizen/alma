package app

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/api"
)

// The dock open report (Windows, 0.4.501, 2560×1440): opening the dock
// from the rail's Tools (wrench) button dropped frames while every other
// animation was smooth. Each frame of the 300 ms width transition laid the
// dock's contents out again at that frame's width, so every tool card's
// text wrapped anew, and the Tools tab decoded every tool part's JSON,
// outputs included, again: tens of milliseconds a frame on a long thread.
// The contents are now laid out at the width the dock settles at and
// clipped by the animating box, as the TSX's overflow-hidden does, and the
// parts' decoded fields are kept between frames.

const dockAnimInput = "a long command that wraps over several lines in the dock " +
	"/Users/someone/workspace/projects/thing/src/components/and/some/more/path"

func dockAnimApp(t *testing.T) (*App, *ui.Tester) {
	t.Helper()
	a, ts := liveApp()
	a.sidebarShown = true
	d0, d1 := 0, 1
	ts.data.Messages = []api.Message{
		{ID: "u1", ThreadID: "t1", Message: api.UIMessage{ID: "u1", Role: "user", Parts: []api.Part{
			narrowPart(t, map[string]any{"type": "text", "text": "run it"}),
		}}, Metadata: api.Meta{Depth: &d0}},
		{ID: "a1", ThreadID: "t1", Message: api.UIMessage{ID: "a1", Role: "assistant", Parts: []api.Part{
			narrowPart(t, map[string]any{"type": "tool-Bash", "toolCallId": "c1", "state": "output-available",
				"input": dockAnimInput, "output": strings.Repeat("out\n", 100), "startedAt": 1790848800000, "durationMs": 240}),
			narrowPart(t, map[string]any{"type": "text", "state": "done", "text": "done"}),
		}}, Metadata: api.Meta{Depth: &d1}},
	}
	s := a.artS()
	s.lastCurrent = "t1"
	s.wsID, s.threadID = "ws1", "t1" // bound: the tab's contents, not "Preparing…"
	s.tab = artTabTools
	tt := ui.NewTester(a.View, 1280, 900)
	for i := 0; i < 5; i++ {
		tt.Frame()
		tt.Advance(500e6)
	}
	tt.Frame()
	return a, tt
}

func TestDockContentDoesNotReflowWhileOpening(t *testing.T) {
	a, tt := dockAnimApp(t)
	s := a.artS()
	if _, ok := tt.Find(artNoSlashBreak(dockAnimInput)); ok {
		t.Fatal("tool run shown with the dock closed")
	}
	a.artOpen(artTabTools)
	tt.Frame()
	type frame struct{ title, input ui.Rect }
	var frames []frame
	effW := a.artEffectiveWidth(1280)
	for i := 0; i < 30; i++ {
		tt.Advance(time.Second / 60)
		if s.renderedW != effW {
			t.Errorf("frame %d: contents laid out %v wide, want the settled %v", i, s.renderedW, effW)
		}
		title, ok1 := tt.Find("Tool Runs")
		in, ok2 := tt.Find(artNoSlashBreak(dockAnimInput))
		if ok1 && ok2 && in.H > 0 {
			frames = append(frames, frame{title, in})
		}
	}
	tt.Advance(time.Second)
	tt.Frame()
	title, ok1 := tt.Find("Tool Runs")
	in, ok2 := tt.Find(artNoSlashBreak(dockAnimInput))
	if !ok1 || !ok2 {
		t.Fatalf("settled dock shows no tool run; texts %q", tt.Texts())
	}
	if len(frames) < 5 {
		t.Fatalf("only %d animation frames showed the contents", len(frames))
	}
	moved := false
	for i, f := range frames {
		if f.title.X != frames[0].title.X {
			moved = true
		}
		// The contents slide in with the dock's edge, at their settled
		// size: the input wraps to the same lines at every frame (Find's
		// boxes are clipped to the dock, so only the height tells).
		if f.input.H != in.H {
			t.Errorf("frame %d: input %v high, settled %v: the contents reflow as the dock widens", i, f.input.H, in.H)
		}
		if dx := f.input.X - f.title.X; dx != in.X-title.X {
			t.Errorf("frame %d: input %v from the title, settled %v", i, dx, in.X-title.X)
		}
	}
	if !moved {
		t.Error("the contents never moved: the dock did not animate open")
	}
	if last := frames[len(frames)-1].title.X; last < title.X {
		t.Errorf("contents at %v while opening, past their settled %v", last, title.X)
	}
}

func TestDockContentDoesNotReflowWhileClosing(t *testing.T) {
	a, tt := dockAnimApp(t)
	a.artOpen(artTabTools)
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	in, ok := tt.Find(artNoSlashBreak(dockAnimInput))
	if !ok {
		t.Fatalf("open dock shows no tool run; texts %q", tt.Texts())
	}
	a.artSetOpen(false)
	tt.Frame()
	seen := 0
	for i := 0; i < 30; i++ {
		tt.Advance(time.Second / 60)
		r, ok := tt.Find(artNoSlashBreak(dockAnimInput))
		if !ok || r.W < 1 {
			continue // clipped away
		}
		seen++
		if r.H != in.H {
			t.Errorf("closing frame %d: input %v high, open %v: the contents reflow as the dock narrows", i, r.H, in.H)
		}
	}
	if seen < 5 {
		t.Fatalf("contents shown in only %d closing frames", seen)
	}
	tt.Advance(time.Second)
	tt.Frame()
	if _, ok := tt.Find(artNoSlashBreak(dockAnimInput)); ok {
		t.Error("tool run still shown after the dock closed")
	}
}

// The Tools tab decodes a part's JSON once, not at every frame, and
// decodes it again when the part changes.
func TestArtToolRunsDecodeOnce(t *testing.T) {
	part := func(state string) api.Part {
		return narrowPart(t, map[string]any{"type": "tool-Read", "toolCallId": "c1", "state": state,
			"input": map[string]any{"file_path": "/a/b.ts"}, "output": "x", "startedAt": 1000, "durationMs": 5})
	}
	msgs := []api.Message{{ID: "a1", Message: api.UIMessage{Role: "assistant", Parts: []api.Part{part("input-available")}}}}
	var cache artToolParseCache
	want := artToolRuns(msgs)
	if got := artToolRunsCached(msgs, &cache); len(got) != 1 || got[0] != want[0] {
		t.Fatalf("cached runs %+v, want %+v", got, want)
	}
	if len(cache.cur) != 1 {
		t.Fatalf("cache holds %d parts, want 1", len(cache.cur))
	}
	// A frame later the same part is not decoded again: what the cache
	// holds for it is what the run shows.
	k, _ := artToolKey(&msgs[0].Message.Parts[0])
	v := cache.cur[k]
	v.name = "from-cache"
	cache.cur[k] = v
	if got := artToolRunsCached(msgs, &cache); got[0].name != "from-cache" {
		t.Errorf("run name %q: the part was decoded again", got[0].name)
	}
	// The part settles (a new row, new JSON): decoded anew, and the old
	// entry forgotten.
	msgs = []api.Message{{ID: "a1", Message: api.UIMessage{Role: "assistant", Parts: []api.Part{part("output-available")}}}}
	got := artToolRunsCached(msgs, &cache)
	if got[0].name != "Read" || got[0].state != "output-available" || !got[0].hasDur || got[0].input != `{"file_path":"/a/b.ts"}` {
		t.Errorf("changed part: run %+v", got[0])
	}
	if len(cache.cur) != 1 {
		t.Errorf("cache holds %d parts after the change, want 1", len(cache.cur))
	}
}
