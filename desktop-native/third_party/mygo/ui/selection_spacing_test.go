package ui

import "testing"

// Shift+Right over runes with letter spacing selects one rune more each
// time, and deleting the selection takes those runes. A composer chip
// spaces its "<" out and its ">" in; Pango puts half of that before the
// glyph, which moved the glyphs off their carets, and the selection was
// made from their x: it skipped the rune before the ">" (Linux).
func TestSelectionOverLetterSpacing(t *testing.T) {
	v := "hi <pdf> there"
	var ed *editor
	first := true
	tt := NewTester(func(c *Context) {
		el := TextAreaBase(c, &v).Lines(2, 10).FontSize(13).AutoFocus()
		el.TextRanges(
			TextRange{Start: 3, End: 4, Color: Color{A: 1}, Spacing: 4.94},
			TextRange{Start: 4, End: 7, Color: Color{R: 1, A: 1}, Weight: 500},
			TextRange{Start: 7, End: 8, Color: Color{A: 1}, Spacing: -4.94})
		ed = el.node().st.editor
		if first {
			el.SetTextSelection(3, 3)
			first = false
		}
	}, 600, 300)
	tt.Frame()
	tt.Frame()
	for i := 1; i <= 6; i++ {
		tt.Key(Shift, KeyRight)
		tt.Frame()
		if a, z := ed.selection(); a != 3 || z != 3+i {
			t.Fatalf("Shift+Right ×%d: selection %d..%d (%v), want 3..%d", i, a, z, ed.selectedRanges(), 3+i)
		}
	}
	tt.Key(0, KeyBackspace)
	tt.Frame()
	if v != "hi there" {
		t.Fatalf("Backspace over the selection: %q, want %q", v, "hi there")
	}
}
