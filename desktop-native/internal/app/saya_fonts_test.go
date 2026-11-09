package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/yetone/alma/desktop-native/internal/herdr"
)

// The terminal's columns line up: a CJK character takes two cells, so a
// table's right border sits at the same x on every row (Discord:
// sayagoodbyeplz).
func TestHdtRowsOnCellGrid(t *testing.T) {
	const family, size = "monospace", 14
	cell := hdtCell(family) * size
	rows := []string{"│操作对象│", "│abcdefgh│", "│屏幕录制 / 输入│"}
	for _, r := range rows {
		rw := hdtShapeRow([]herdr.AnsiSpan{{Text: r}}, family, size)
		cols := 0
		for _, g := range herdr.Graphemes(r) {
			cols += herdr.CellWidth(g)
		}
		if want := float32(cols) * cell; abs32(rw.w-want) > 0.01 {
			t.Errorf("%q: width %v, want %d cells = %v", r, rw.w, cols, want)
		}
		last := len(rw.text) - 1
		if want := float32(cols-1) * cell; abs32(rw.xs[last]-want) > 0.01 {
			t.Errorf("%q: last border at %v, want %v", r, rw.xs[last], want)
		}
	}
}

func TestHdsGlyphFamily(t *testing.T) {
	if !hdsHasPrivateUse("π >  SEQ") || !hdsHasPrivateUse("\U000F0001") || hdsHasPrivateUse("π > SEQ: 中文 ✓") {
		t.Fatal("private-use detection")
	}
	if got := hdsGlyphFamily("", `"JetBrainsMono Nerd Font", monospace`); got != `system-ui, "JetBrainsMono Nerd Font", monospace` {
		t.Fatalf("got %q", got)
	}
	if got := hdsGlyphFamily(`"PingFang UI SC"`, "Menlo"); got != `"PingFang UI SC", Menlo` {
		t.Fatalf("got %q", got)
	}
}

// Settings follows ui.fontSize as the main window does.
func TestSettingsFollowsUIFontSize(t *testing.T) {
	height := func(size float64) (float32, string) {
		a := New()
		a.settingsTree = map[string]any{"ui": map[string]any{"fontSize": size}}
		tt := ui.NewTester(a.SettingsView, 980, 740)
		tt.Frame()
		tt.Frame()
		for _, s := range tt.Texts() {
			if len(s) >= 4 {
				if r, ok := tt.Find(s); ok && r.H > 0 {
					return r.H, s
				}
			}
		}
		t.Fatal("no text in Settings")
		return 0, ""
	}
	small, s1 := height(13)
	big, s2 := height(26)
	if s1 != s2 || big < small*1.6 {
		t.Fatalf("%q at 13px is %v tall, %q at 26px %v", s1, small, s2, big)
	}
}
