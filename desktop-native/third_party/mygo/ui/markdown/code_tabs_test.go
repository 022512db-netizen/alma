package markdown

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown/parser"
)

// A tab-indented code block shows its indentation, as spaces to the next
// tab stop, and copies back its tabs.
func TestCodeBlockTabs(t *testing.T) {
	src := "```go\nfunc f() {\n\tif x {\n\t\treturn\n\t}\n}\n```\n"
	st := newState()
	st.doc = parser.New(parser.Default)
	st.doc.Set(src)
	blk := -1
	for i := 0; i < st.doc.Len(); i++ {
		if st.doc.Block(i).Kind == parser.CodeBlock {
			blk = i
		}
	}
	if blk < 0 {
		t.Fatal("no code block")
	}
	st.th.CodeColors = editor.DefaultTheme(ui.LightTheme())
	cs := st.codeState(blk)
	st.highlight(cs, blk)
	var shown strings.Builder
	for _, sp := range cs.chunks[0].spans {
		shown.WriteString(sp.Text)
	}
	want := "func f() {\n    if x {\n        return\n    }\n}"
	if shown.String() != want {
		t.Fatalf("shown %q, want %q", shown.String(), want)
	}
	st.elems = []elemInfo{{id: 3, block: blk, line: 0}}
	text := shown.String()
	all := ui.SelectedText{ID: 3, Text: text, Start: 0, End: len([]rune(text))}
	if got := st.copyText([]ui.SelectedText{all}); got != "func f() {\n\tif x {\n\t\treturn\n\t}\n}" {
		t.Errorf("copied %q", got)
	}
	// "return" alone: shown runes 30..36.
	at := strings.Index(text, "return")
	part := ui.SelectedText{ID: 3, Text: text, Start: at, End: at + 6}
	if got := st.copyText([]ui.SelectedText{part}); got != "return" {
		t.Errorf("part copied %q", got)
	}
	if got := st.copyMarkdown([]ui.SelectedText{part}); got != "return" {
		t.Errorf("part as Markdown %q", got)
	}
	// From the middle of an indent to the end of line 2.
	line2 := strings.Index(text, "        return")
	mid := ui.SelectedText{ID: 3, Text: text, Start: line2 + 2, End: at + 6}
	if got := st.copyText([]ui.SelectedText{mid}); got != "\t\treturn" {
		t.Errorf("mid copied %q", got)
	}
	if got := st.copyMarkdown([]ui.SelectedText{all}); got != strings.TrimSuffix(src, "\n") {
		t.Errorf("whole as Markdown %q", got)
	}
}
