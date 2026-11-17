package markdown

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"
)

// Copying an alert keeps its Markdown: from its title or its first word,
// the > [!WARNING] line comes too (after T3Code #35932).
func TestCopyAlertKeepsMarker(t *testing.T) {
	src := "Before.\n\n> [!WARNING]\n> Back up first.\n\nAfter."
	st := newState()
	st.doc = parser.New(parser.Default)
	st.doc.Set(src)
	body := -1
	for i := 0; i < st.doc.Len(); i++ {
		b := st.doc.Block(i)
		if b.Kind == parser.Paragraph && b.Parent > 0 && st.doc.Block(b.Parent).Alert == "warning" {
			body = i
		}
	}
	if body < 0 {
		t.Fatal("no alert body")
	}
	st.elems = []elemInfo{{id: 7, block: body, line: -1}}
	text := "Back up first."
	whole := ui.SelectedText{ID: 7, Text: text, Start: 0, End: len(text)}
	title := ui.SelectedText{ID: 99, Text: "Warning", Start: 0, End: 7}
	want := "> [!WARNING]\n> Back up first."
	if got := st.copyMarkdown([]ui.SelectedText{title, whole}); got != want {
		t.Errorf("title and body: %q, want %q", got, want)
	}
	if got := st.copyMarkdown([]ui.SelectedText{whole}); got != want {
		t.Errorf("body: %q, want %q", got, want)
	}
	// Part of the body is only that part.
	part := ui.SelectedText{ID: 7, Text: text, Start: 5, End: 7}
	if got := st.copyMarkdown([]ui.SelectedText{part}); got == want {
		t.Errorf("part: %q took the marker", got)
	}
}
