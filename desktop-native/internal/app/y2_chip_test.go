package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/yetone/alma/desktop-native/internal/theme"
)

// The compaction chip shows the help cursor and, on hover, the rich
// tooltip: the title over the muted saved line.
func TestY2ChipHelpTooltip(t *testing.T) {
	a := New()
	p := theme.Light()
	info := &y2CompactionInfo{count: 8, saved: 1341}
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Padding(100, 100, 100, 100).Children(func() { a.y2CompactedChip(c, p, info) })
	}, 600, 400)
	tt.Frame()
	r, ok := tt.Find("8 messages compacted")
	if !ok {
		t.Fatalf("no chip: %q", tt.Texts())
	}
	tt.Move(r.X+r.W/2, r.Y+r.H/2)
	for i := 0; i < 30; i++ {
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
	if tt.Cursor() != ui.CursorHelp {
		t.Errorf("cursor %v, want help", tt.Cursor())
	}
	if !tt.HasText("Context Compacted") || !tt.HasText("Saved ~1,341 tokens") {
		t.Errorf("tooltip texts %q", tt.Texts())
	}
}
