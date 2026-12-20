package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// A streamed Edit's new lines push the lines below them down: until the
// next highlight pass those keep the colours they had, and the line being
// written keeps its head's, rather than the diff flashing to plain ink
// (Discord: tangcuyu).
func TestW6DiffSpansKeepColoursWhileStreaming(t *testing.T) {
	ink, kw := ui.Hex("#111111"), ui.Hex("#c678dd")
	old := "func a() {\n\treturn 1\n}\nfunc b() {}"
	st := &w6DiffState{}
	st.lines, _ = w6DiffLines(old, "func a() {\n\tx := 2", 1)
	pass := func() {
		st.hl = make([][]ui.Span, len(st.lines))
		st.hlText = make([]string, len(st.lines))
		st.hlBy = nil
		for i, l := range st.lines {
			st.hlText[i] = l.text
			st.hl[i] = []ui.Span{{Text: artExpandTabs(l.text), Color: kw}}
		}
	}
	pass()
	st.lines, _ = w6DiffLines(old, "func a() {\n\tx := 2\n\ty := 3\n\treturn x", 1)
	for i, l := range st.lines {
		sp := w6DiffSpans(st, i, ink)
		got := ""
		for _, s := range sp {
			got += s.Text
		}
		if got != artExpandTabs(l.text) {
			t.Fatalf("line %d %q drawn as %q", i, l.text, got)
		}
		if l.text == "}" || l.text == "func b() {}" || l.text == "\treturn 1" {
			if sp[0].Color != kw {
				t.Errorf("line %d %q moved down and lost its colours", i, l.text)
			}
		}
	}
	// the line being written: "\tx := 2" grows to "\tx := 22"
	st.lines, _ = w6DiffLines(old, "func a() {\n\tx := 2", 1)
	pass()
	st.lines, _ = w6DiffLines(old, "func a() {\n\tx := 22", 1)
	for i, l := range st.lines {
		if l.text != "\tx := 22" {
			continue
		}
		sp := w6DiffSpans(st, i, ink)
		if len(sp) != 2 || sp[0].Color != kw || sp[1].Text != "2" || sp[1].Color != ink {
			t.Errorf("the line being written drew %+v, want its head coloured and the new tail plain", sp)
		}
	}
}
