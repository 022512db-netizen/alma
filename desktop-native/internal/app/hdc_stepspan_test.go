package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

func TestHdcStepsSpans(t *testing.T) {
	t0 := time.Date(2026, 12, 16, 5, 0, 0, 0, time.UTC)
	at := func(s int) time.Time { return t0.Add(time.Duration(s) * time.Second) }
	tool := func(id string, s int) herdr.ChatItem {
		return herdr.ChatItem{ID: id, Kind: herdr.KindTool, Time: at(s), Tool: &herdr.ToolCall{ID: id, Name: "Bash", Done: true}}
	}
	items := []herdr.ChatItem{
		{ID: "u", Kind: herdr.KindUser, Time: at(0)},
		{ID: "th", Kind: herdr.KindThinking, Time: at(4)},
		tool("t1", 5),
		tool("t2", 30),
		{ID: "a1", Kind: herdr.KindAssistant, Time: at(72)},
		tool("t3", 80),
		{ID: "r", Kind: herdr.KindRecap, Time: at(500)},
		{ID: "a2", Kind: herdr.KindAssistant, Time: at(95)},
		tool("t4", 100), // the turn ends on a call: its own time ends it
		{ID: "u2", Kind: herdr.KindUser, Time: at(4000)},
	}
	got := hdcStepsSpans(items, 0, len(items))
	want := map[string]time.Duration{"th": 72 * time.Second, "t3": 23 * time.Second, "t4": 5 * time.Second}
	if len(got) != len(want) {
		t.Fatalf("spans %v, want %v", got, want)
	}
	for id, d := range want {
		if got[id] != d {
			t.Errorf("span of %s = %v, want %v", id, got[id], d)
		}
	}
	// A window starting inside the list still reads the item before it.
	if d := hdcStepsSpans(items, 5, 7)["t3"]; d != 23*time.Second {
		t.Errorf("windowed span = %v, want 23s", d)
	}
	// No start known: none.
	if d := hdcStepsSpans(items[1:], 0, 4)["th"]; d != 0 {
		t.Errorf("span with no item before = %v, want 0", d)
	}
}

// The span sits after the run's line, whole, however long the line is; a
// run still going shows none.
func TestHdcStepsGroupDrawsItsSpan(t *testing.T) {
	steps := []herdr.ChatItem{
		{ID: "t1", Kind: herdr.KindTool, Tool: &herdr.ToolCall{ID: "c1", Name: "Bash", Done: true}},
		{ID: "t2", Kind: herdr.KindTool, Tool: &herdr.ToolCall{ID: "c2", Name: "Read", Done: true}},
		{ID: "t3", Kind: herdr.KindTool, Tool: &herdr.ToolCall{ID: "c3", Name: "WebSearch", Done: true}},
		{ID: "t4", Kind: herdr.KindTool, Tool: &herdr.ToolCall{ID: "c4", Name: "Edit", Done: true}},
	}
	a := &App{}
	ps := &hdcPaneSt{open: map[string]bool{}, sel: &hdcSel{Pane: herdr.ChatPane{AgentStatus: "done"}}}
	const w = 200
	var span time.Duration = 72 * time.Second
	items := steps
	view := func(c *ui.Context) {
		p := theme.For(true)
		c.SetTheme(p.UI())
		ui.Column(c).Fill().Padding(10).Background(p.Background).Children(func() {
			a.hdcStepsGroup(c, p, ps, items, true, span)
		})
	}
	tt := ui.NewTester(view, w, 60)
	tt.SetScale(2)
	tt.SetDark(true)
	rfFrames(tt, 10)
	rfSave(t, tt, "herdr-steps-span-dark")
	r, ok := tt.Find("1m 12s")
	if !ok {
		t.Fatalf("no span; texts: %v", tt.Texts())
	}
	if r.X+r.W > w-10+0.5 {
		t.Errorf("span runs out of the line: x %.1f w %.1f", r.X, r.W)
	}
	var tools []*herdr.ToolCall
	for _, it := range steps {
		tools = append(tools, it.Tool)
	}
	line, ok := tt.Find(hdcStepsSummary(tools))
	if !ok {
		t.Fatalf("no line; texts: %v", tt.Texts())
	}
	// One line: the span's text sits on the line's own baseline.
	if d := (r.Y + r.H) - (line.Y + line.H); d > 0.5 || d < -0.5 || r.H != line.H {
		t.Errorf("span (y %.1f h %.1f) off the line (y %.1f h %.1f)", r.Y, r.H, line.Y, line.H)
	}
	if line.X+line.W > r.X+0.5 {
		t.Errorf("the line (to %.1f) runs over the span (at %.1f)", line.X+line.W, r.X)
	}

	items = append(append([]herdr.ChatItem(nil), steps[:3]...), herdr.ChatItem{ID: "t5", Kind: herdr.KindTool, Tool: &herdr.ToolCall{ID: "c5", Name: "Bash"}})
	rfFrames(tt, 5)
	if _, ok := tt.Find("1m 12s"); ok {
		t.Errorf("a run still going shows a span")
	}
}
