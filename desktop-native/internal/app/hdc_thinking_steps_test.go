package app

import (
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/herdr"
	"github.com/yetone/alma/desktop-native/internal/i18n"
	"github.com/yetone/alma/desktop-native/internal/theme"
)

// Consecutive thinking and step tool calls between messages fold into one
// activity run (mirroring Alma Chat's ActivitySegment) so a long multi-step
// turn does not flood the chat with dozens of stacked "Thought · 1 other step"
// lines, while a standalone thinking with no tools stays on its own.
func TestHdcThinkingIsNotFoldedIntoTheCalls(t *testing.T) {
	tool := func(id string) herdr.ChatItem {
		return herdr.ChatItem{ID: id, Kind: herdr.KindTool, Tool: &herdr.ToolCall{ID: "k" + id, Name: "bash", Done: true}}
	}
	turn := []herdr.ChatItem{
		{ID: "u0", Kind: herdr.KindUser},
		{ID: "k0", Kind: herdr.KindThinking, Text: "first"},
		tool("t0"), tool("t1"),
		{ID: "k1", Kind: herdr.KindThinking, Text: "then"},
		tool("t2"),
		{ID: "a0", Kind: herdr.KindAssistant},
		{ID: "k2", Kind: herdr.KindThinking, Text: "last"},
	}
	var got [][]string
	for _, g := range hdcStepGroups(turn) {
		var ids []string
		for _, it := range g {
			ids = append(ids, it.ID)
		}
		got = append(got, ids)
	}
	want := [][]string{{"u0"}, {"k0", "t0", "t1", "k1", "t2"}, {"a0"}, {"k2"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("groups = %v, want %v", got, want)
	}
}

// Thinking items and tool rows inside an expanded steps rail (and live
// thinking before expanding) share the same left edge so interleaved steps do
// not zig-zag horizontally.
func TestHdcStepsRailLeftAlignment(t *testing.T) {
	prev := i18n.Language()
	i18n.SetLanguage("en")
	defer i18n.SetLanguage(prev)

	t0 := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	items := []herdr.ChatItem{
		{ID: "u1", Kind: herdr.KindUser, Text: "Find the setting", Time: t0},
		{ID: "t1", Kind: herdr.KindTool, Time: t0.Add(2 * time.Second), Tool: &herdr.ToolCall{ID: "c1", Name: "Glob", Summary: "*", Done: true}},
		{ID: "k1", Kind: herdr.KindThinking, Text: "Checking the desktop native paths first.", Time: t0.Add(11 * time.Second)},
		{ID: "t2", Kind: herdr.KindTool, Time: t0.Add(12 * time.Second), Tool: &herdr.ToolCall{ID: "c2", Name: "Read", Summary: "desktop-native/internal/app/hdc_items.go", Done: true}},
		{ID: "k2", Kind: herdr.KindThinking, Text: "Comparing tool row inset against thinking body.", Time: t0.Add(21 * time.Second)},
		{ID: "t3", Kind: herdr.KindTool, Time: t0.Add(22 * time.Second), Tool: &herdr.ToolCall{ID: "c3", Name: "Grep", Summary: "hdcStepsGroup", Done: true, IsError: true}},
	}
	steps := items[1:]
	a := &App{}

	// 1) Expanded steps rail: Thought label, thinking body, and tool icon all
	// start at the exact same X.
	ps := &hdcPaneSt{
		open:      map[string]bool{"steps:t1": true},
		sel:       &hdcSel{Pane: herdr.ChatPane{AgentStatus: "done"}},
		citeItems: items,
	}
	view := func(c *ui.Context) {
		p := theme.For(true)
		c.SetTheme(p.UI())
		ui.Column(c).Fill().Padding(19.5).Background(p.Background).Children(func() {
			a.hdcStepsGroup(c, p, ps, steps, true)
		})
	}
	tt := ui.NewTester(view, 540, 320)
	tt.SetScale(2)
	tt.SetDark(true)
	rfFrames(tt, 30)

	thoughtLbl, ok := tt.Find("Thought for 9s")
	if !ok {
		t.Fatalf("missing Thought for 9s label; texts: %v", tt.Texts())
	}
	thoughtBody, ok := tt.Find("Checking the desktop native paths first.")
	if !ok {
		t.Fatalf("missing thinking body; texts: %v", tt.Texts())
	}
	toolName, ok := tt.Find("Read")
	if !ok {
		t.Fatalf("missing Read tool row; texts: %v", tt.Texts())
	}
	// Inside hdcToolCard, the 11.375px icon + 6.5px gap precede the tool name.
	toolIconX := toolName.X - (11.375 + 6.5)
	if math.Abs(float64(thoughtLbl.X-toolIconX)) > 0.5 {
		t.Fatalf("Thought label X=%.2f != tool icon X=%.2f (Read name X=%.2f)", thoughtLbl.X, toolIconX, toolName.X)
	}
	if math.Abs(float64(thoughtBody.X-toolIconX)) > 0.5 {
		t.Fatalf("thinking body X=%.2f != tool icon X=%.2f", thoughtBody.X, toolIconX)
	}
	// Hover Read row to inspect visual hover fill spacing as well.
	tt.Move(toolName.X+10, toolName.Y+toolName.H/2)
	rfFrames(tt, 15)
	rfSave(t, tt, "herdr-steps-rail-align-dark")

	// 2) Unexpanded live thinking aligns with the same rail content X.
	liveItems := []herdr.ChatItem{
		items[0],
		items[1],
		{ID: "k-live", Kind: herdr.KindThinking, Text: "Live reasoning under the steps rail.", Time: t0.Add(10 * time.Second)},
	}
	psLive := &hdcPaneSt{
		open:      map[string]bool{},
		sel:       &hdcSel{Pane: herdr.ChatPane{AgentStatus: "working"}},
		citeItems: liveItems,
	}
	liveView := func(c *ui.Context) {
		p := theme.For(true)
		c.SetTheme(p.UI())
		ui.Column(c).Fill().Padding(19.5).Background(p.Background).Children(func() {
			a.hdcStepsGroup(c, p, psLive, liveItems[1:], false)
		})
	}
	ttLive := ui.NewTester(liveView, 540, 180)
	ttLive.SetScale(2)
	ttLive.SetDark(true)
	rfFrames(ttLive, 15)
	liveBody, ok := ttLive.Find("Live reasoning under the steps rail.")
	if !ok {
		t.Fatalf("missing live thinking body; texts: %v", ttLive.Texts())
	}
	if math.Abs(float64(liveBody.X-toolIconX)) > 0.5 {
		t.Fatalf("live thinking body X=%.2f != expanded rail content X=%.2f", liveBody.X, toolIconX)
	}
	rfSave(t, ttLive, "herdr-steps-rail-live-dark")
}
